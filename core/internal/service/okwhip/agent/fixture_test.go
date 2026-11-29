package agent

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/authz"
	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

type agentFixture struct {
	db       gdb.DB
	store    *Store
	owner    authz.Principal
	readonly authz.Principal
}

func newAgentFixture(t *testing.T) *agentFixture {
	t.Helper()
	if os.Getenv("UM_TEST_POSTGRES") != "true" {
		t.Skip("set UM_TEST_POSTGRES=true with shared PG lease")
	}
	for _, key := range []string{"BILLIONMAIL_OKWHIP_MCP_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED"} {
		t.Setenv(key, "true")
	}
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("um_identity_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	node.Namespace = schema
	db, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Close(ctx)
		if _, err := admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`); err != nil {
			t.Error(err)
		}
		_ = admin.Close(ctx)
	})
	f := &agentFixture{db: db, store: NewStore(db)}
	tree, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "..", "database_initialization", "rbac.go"), nil, 0)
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
		for _, item := range assignment.Rhs[0].(*ast.CompositeLit).Elts {
			value, err := strconv.Unquote(item.(*ast.BasicLit).Value)
			if err != nil {
				t.Fatal(err)
			}
			ddl = append(ddl, value)
		}
		return false
	})
	if len(ddl) != 5 {
		t.Fatal("original RBAC inventory changed", len(ddl))
	}
	for _, statement := range ddl {
		f.exec(t, statement)
	}
	for repeat := 0; repeat < 2; repeat++ {
		if err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error { return InitializeTx(ctx, tx) }); err != nil {
			t.Fatal(err)
		}
	}
	if f.count(t, `SELECT COUNT(*) FROM account`) != 0 || f.count(t, `SELECT COUNT(*) FROM account_role`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_tokens`) != 0 {
		t.Fatal("startup bound or issued an identity")
	}
	if f.count(t, `SELECT COUNT(*) FROM role WHERE role_name='agent'`) != 1 || f.count(t, `SELECT COUNT(*) FROM role_permission`) != len(authz.AgentActions()) {
		t.Fatal("least privilege role initialization")
	}
	f.exec(t, `INSERT INTO role(role_name,status) VALUES ('admin',1),('readonly',1)`)
	row, err := db.GetOne(ctx, `INSERT INTO account(username,password,email,status) VALUES ('fixture-owner','!synthetic','',1) RETURNING account_id`)
	if err != nil {
		t.Fatal(err)
	}
	f.owner = authz.Principal{Channel: "ui", AccountID: row["account_id"].Int64()}
	f.exec(t, `INSERT INTO account_role(account_id,role_id) SELECT ?,role_id FROM role WHERE role_name='admin'`, f.owner.AccountID)
	row, err = db.GetOne(ctx, `INSERT INTO account(username,password,email,status) VALUES ('fixture-readonly','!synthetic','',1) RETURNING account_id`)
	if err != nil {
		t.Fatal(err)
	}
	f.readonly = authz.Principal{Channel: "ui", AccountID: row["account_id"].Int64()}
	f.exec(t, `INSERT INTO account_role(account_id,role_id) SELECT ?,role_id FROM role WHERE role_name='readonly'`, f.readonly.AccountID)
	return f
}
func (f *agentFixture) exec(t *testing.T, sql string, args ...interface{}) {
	t.Helper()
	if _, err := f.db.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}
func (f *agentFixture) count(t *testing.T, sql string, args ...interface{}) int {
	t.Helper()
	count, err := f.db.GetCount(context.Background(), sql, args...)
	if err != nil {
		t.Fatal(err)
	}
	return count
}
func (f *agentFixture) issue(t *testing.T, client string) IssuedToken {
	t.Helper()
	scopes := []string{}
	for _, action := range authz.AvailableAgentActions() {
		scopes = append(scopes, string(action))
	}
	result, err := f.store.Issue(context.Background(), f.owner, IssueInput{ClientID: client, Scopes: scopes, Confirm: true, IdempotencyKey: "fixture-issue-" + client})
	if err != nil {
		t.Fatal(err)
	}
	return result
}
func (f *agentFixture) identity(t *testing.T, token IssuedToken) Identity {
	t.Helper()
	result, err := f.store.Authenticate(context.Background(), token.Token)
	if err != nil {
		t.Fatal(err)
	}
	return result
}
