package authz_test

import (
	"context"
	"fmt"
	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func fixture(t *testing.T, defaultDB bool) gdb.DB {
	t.Helper()
	if os.Getenv("BM4_TEST_POSTGRES") != "true" {
		t.Skip("set BM4_TEST_POSTGRES=true for isolated PostgreSQL")
	}
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("bm4_rbac_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	node.Namespace = schema
	var db gdb.DB
	if defaultDB {
		if err = gdb.SetConfig(gdb.Config{"default": {node}}); err != nil {
			t.Fatal(err)
		}
		db = g.DB()
	} else {
		db, err = gdb.New(node)
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_ = db.Close(ctx)
		_, err := admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`)
		if err != nil {
			t.Error(err)
		}
		_ = admin.Close(ctx)
	})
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
		list := assignment.Rhs[0].(*ast.CompositeLit)
		for _, item := range list.Elts {
			text, err := strconv.Unquote(item.(*ast.BasicLit).Value)
			if err != nil {
				t.Fatal(err)
			}
			ddl = append(ddl, text)
		}
		return false
	})
	if len(ddl) != 5 {
		t.Fatalf("expected original five RBAC tables, got %d", len(ddl))
	}
	for _, statement := range append(ddl, `CREATE TABLE bm_options(name TEXT PRIMARY KEY,value TEXT NOT NULL)`) {
		if _, err = db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func execSQL(t *testing.T, db gdb.DB, query string, args ...interface{}) {
	t.Helper()
	if _, err := db.Exec(context.Background(), query, args...); err != nil {
		t.Fatal(err)
	}
}
func count(t *testing.T, db gdb.DB, table string) int {
	t.Helper()
	value, err := db.GetCount(context.Background(), "SELECT COUNT(*) FROM "+table)
	if err != nil {
		t.Fatal(err)
	}
	return value
}
