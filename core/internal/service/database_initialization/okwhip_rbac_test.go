package database_initialization

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

func TestBM4RegisteredHandlerErrorPropagation(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", strconv.FormatBool(enabled))
			previousHandlers, previousError := registeredHandlers, bm4InitializationError
			t.Cleanup(func() { registeredHandlers, bm4InitializationError = previousHandlers, previousError })
			failure := errors.New("synthetic BM4 migration failure")
			ranBefore, ranAfter := false, false
			registeredHandlers = []func(){func() { ranBefore = true; recordBM4InitializationError(failure) }, func() { ranAfter = true }}
			err := runRegisteredHandlers()
			if !ranBefore {
				t.Fatal("registered handler did not run")
			}
			if enabled {
				if !errors.Is(err, failure) || !strings.Contains(err.Error(), "BM4 initialization failed") || ranAfter {
					t.Fatalf("migration failure not propagated before next handler: err=%v next=%v", err, ranAfter)
				}
			} else if err != nil || !ranAfter || len(registeredHandlers) != 0 {
				t.Fatalf("disabled compatibility changed: err=%v next=%v handlers=%d", err, ranAfter, len(registeredHandlers))
			}
		})
	}
}

func TestBM4RegisteredHandlersClearStaleError(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	previousHandlers, previousError := registeredHandlers, bm4InitializationError
	t.Cleanup(func() { registeredHandlers, bm4InitializationError = previousHandlers, previousError })
	bm4InitializationError = errors.New("old synthetic failure")
	ran := 0
	registeredHandlers = []func(){func() { ran++ }, func() { ran++ }}
	if err := runRegisteredHandlers(); err != nil || ran != 2 || len(registeredHandlers) != 0 {
		t.Fatalf("successful initialization retained stale failure or handlers: err=%v ran=%d handlers=%d", err, ran, len(registeredHandlers))
	}
}

func TestBM4ExistingAdminInitialization(t *testing.T) {
	if os.Getenv("BM4_TEST_POSTGRES") != "true" {
		t.Skip("set BM4_TEST_POSTGRES=true for isolated PostgreSQL initialization")
	}
	// Isolate mutable providers and package initialization state from other tests.
	t.Setenv("BM4_INIT_WRAPPER_FIXTURE", "true")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestBM4ExistingAdminInitializationFixture$", "-test.v", "-test.timeout=25s")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("initialization PostgreSQL subprocess: %v\n%s", err, output)
	} else {
		t.Logf("%s", output)
	}
}

func TestBM4ExistingAdminInitializationFixture(t *testing.T) {
	if os.Getenv("BM4_INIT_WRAPPER_FIXTURE") != "true" {
		t.Skip("subprocess-only administrator initialization fixture")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	db := bm4InitializationFixture(t)
	ctx := context.Background()
	execute := func(query string) {
		t.Helper()
		if _, err := db.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range []string{
		`INSERT INTO account(account_id,username,password,email,status) VALUES (71,'retained-admin','synthetic-existing-hash','admin@example.invalid',1),(72,'ordinary-account','synthetic-ordinary-hash','ordinary@example.invalid',1)`,
		`INSERT INTO role(role_id,role_name,description,status) VALUES (17,'admin','Existing administrator',1),(31,'ordinary-role','Existing non-admin role',1)`,
		`INSERT INTO account_role(account_id,role_id) VALUES (71,17),(72,31)`,
		`INSERT INTO bm_options(name,value) VALUES ('API_TOKEN','synthetic-existing-api-token')`,
	} {
		execute(query)
	}
	previousCredentials := bm4InitialCredentials
	t.Cleanup(func() { bm4InitialCredentials = previousCredentials })
	credentialCalls := 0
	bm4InitialCredentials = func() (string, string, error) {
		credentialCalls++
		return "", "", errors.New("existing account initialization must not read credentials")
	}
	for run := 1; run <= 2; run++ {
		if err := initializeBM4RBAC(ctx, db); err != nil {
			t.Fatalf("existing admin wrapper run %d: %v", run, err)
		}
		if credentialCalls != 0 {
			t.Fatalf("existing administrator requested credentials %d times", credentialCalls)
		}
		admin, err := db.GetOne(ctx, `SELECT account_id,username,password FROM account WHERE account_id=71`)
		if err != nil || admin["account_id"].Int64() != 71 || admin["username"].String() != "retained-admin" || admin["password"].String() != "synthetic-existing-hash" {
			t.Fatal("existing administrator identity or password changed")
		}
		option, err := db.GetOne(ctx, `SELECT value FROM bm_options WHERE name='API_TOKEN'`)
		if err != nil || option["value"].String() != "synthetic-existing-api-token" {
			t.Fatal("existing API token changed")
		}
		counts := []struct {
			query string
			want  int
		}{
			{`SELECT COUNT(*) FROM account`, 2},
			{`SELECT COUNT(*) FROM account_role`, 2},
			{`SELECT COUNT(*) FROM account_role WHERE account_id=72 AND role_id=17`, 0},
			{`SELECT COUNT(*) FROM role WHERE role_name='readonly'`, 1},
			{`SELECT COUNT(*) FROM role_permission rp JOIN role r ON r.role_id=rp.role_id WHERE r.role_name='readonly'`, 3},
		}
		for _, check := range counts {
			got, err := db.GetCount(ctx, check.query)
			if err != nil || got != check.want {
				t.Fatalf("migration idempotence/membership invariant failed: got=%d want=%d err=%v", got, check.want, err)
			}
		}
	}
	// Connect an actual migration error to the initialization-handler boundary.
	previousHandlers, previousError := registeredHandlers, bm4InitializationError
	t.Cleanup(func() { registeredHandlers, bm4InitializationError = previousHandlers, previousError })
	execute(`DROP TABLE role_permission`)
	ranAfter := false
	registeredHandlers = []func(){func() { recordBM4InitializationError(initializeBM4RBAC(ctx, db)) }, func() { ranAfter = true }}
	err := runRegisteredHandlers()
	if err == nil || !strings.Contains(err.Error(), "role_permission") || ranAfter || credentialCalls != 0 {
		t.Fatalf("actual migration error did not stop initialization: err=%v next=%v credentials=%d", err, ranAfter, credentialCalls)
	}
}

func bm4InitializationFixture(t *testing.T) gdb.DB {
	t.Helper()
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("bm4_init_wrapper_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	node.Namespace = schema
	if err = gdb.SetConfig(gdb.Config{"default": {node}}); err != nil {
		t.Fatal(err)
	}
	db := g.DB()
	t.Cleanup(func() {
		_ = db.Close(ctx)
		if _, err := admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`); err != nil {
			t.Error(err)
		}
		_ = admin.Close(ctx)
	})
	// Execute the production table definitions, not a separate substitute schema.
	tree, err := parser.ParseFile(token.NewFileSet(), "rbac.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var ddl []string
	ast.Inspect(tree, func(node ast.Node) bool {
		assignment, ok := node.(*ast.AssignStmt)
		if !ok || len(assignment.Lhs) != 1 || len(assignment.Rhs) != 1 {
			return true
		}
		name, ok := assignment.Lhs[0].(*ast.Ident)
		if !ok || name.Name != "rbacSQLList" {
			return true
		}
		list, ok := assignment.Rhs[0].(*ast.CompositeLit)
		if !ok {
			t.Fatal("RBAC table definitions must remain a string list")
		}
		for _, item := range list.Elts {
			literal, ok := item.(*ast.BasicLit)
			if !ok {
				t.Fatal("RBAC table definition is not a string literal")
			}
			statement, err := strconv.Unquote(literal.Value)
			if err != nil {
				t.Fatal(err)
			}
			ddl = append(ddl, statement)
		}
		return false
	})
	if len(ddl) != 5 {
		t.Fatalf("expected five production RBAC table definitions, got %d", len(ddl))
	}
	for _, statement := range append(ddl, `CREATE TABLE bm_options(name TEXT PRIMARY KEY,value TEXT NOT NULL)`) {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	return db
}
