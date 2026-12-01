package rbac

import (
	"billionmail-core/internal/service/public"
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

// Run under the existing shared PostgreSQL fixture lease, with -p 1. The test
// owns only this disposable schema and uses exclusively synthetic credentials.
func TestAPITokenDatabaseRotationAndRevocation(t *testing.T) {
	if os.Getenv("BM4_TEST_POSTGRES") != "true" {
		t.Skip("set BM4_TEST_POSTGRES=true under the shared fixture lease")
	}
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("api_token_rotation_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	node.Namespace = schema
	if err := gdb.SetConfig(gdb.Config{"default": {node}}); err != nil {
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
	if _, err := db.Exec(ctx, `CREATE TABLE bm_options(name TEXT PRIMARY KEY,value TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	s := &JWTService{Secret: "synthetic-db-token-secret"} // no injected reader
	old, _, err := s.GenerateApiToken(7, "synthetic-owner", []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	writer, staleReader := public.NewOptionsMgr(), public.NewOptionsMgr()
	if err := writer.SetOption(ctx, "API_TOKEN", old); err != nil {
		t.Fatal(err)
	}
	var cached string
	if err := staleReader.GetOption(ctx, "API_TOKEN", &cached); err != nil || cached != old {
		t.Fatal("fixture did not prime independent options cache")
	}
	if _, err := s.ParseAccessToken(old); err != nil {
		t.Fatal("verbatim stored API token rejected")
	}
	newToken, _, err := s.GenerateApiToken(7, "synthetic-owner", []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	// This is the same production write used by RegenerateAPIToken.
	if err := writer.SetOption(ctx, "API_TOKEN", newToken); err != nil {
		t.Fatal(err)
	}
	if err := staleReader.GetOption(ctx, "API_TOKEN", &cached); err != nil || cached != old {
		t.Fatal("fixture did not retain the other process's stale cached token")
	}
	if _, err := s.ParseAccessToken(old); err == nil {
		t.Fatal("old token accepted after current DB value changed")
	}
	if _, err := s.ParseAccessToken(newToken); err != nil {
		t.Fatal("new database token rejected")
	}
	if _, err := db.Model("bm_options").Where("name", "API_TOKEN").Delete(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ParseAccessToken(newToken); err == nil {
		t.Fatal("missing database token accepted")
	}
	if _, err := db.Exec(ctx, `DROP TABLE bm_options`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ParseAccessToken(newToken); err == nil {
		t.Fatal("database read failure accepted")
	}
}
