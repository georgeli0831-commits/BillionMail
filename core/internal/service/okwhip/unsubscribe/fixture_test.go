package unsubscribe

import (
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

func fixture(t *testing.T) *Store {
	t.Helper()
	if os.Getenv("U2_TEST_POSTGRES") != "true" {
		t.Skip("set U2_TEST_POSTGRES=true with the shared fixture lease")
	}
	enableU2(t)
	ctx := context.Background()
	config := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(config)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("u2_store_%d", time.Now().UnixNano())
	exec(t, admin, `CREATE SCHEMA "`+schema+`"`)
	config.Namespace = schema
	db, err := gdb.New(config)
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
	for repeat := 0; repeat < 2; repeat++ {
		for _, statement := range append(suppression.SchemaStatements(), SchemaStatements()...) {
			exec(t, db, statement)
		}
	}
	return New(db)
}

func exec(t *testing.T, db gdb.DB, query string, args ...interface{}) {
	t.Helper()
	if _, err := db.Exec(context.Background(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, s *Store, table string) int {
	t.Helper()
	n, err := s.DB.GetCount(context.Background(), "SELECT COUNT(*) FROM "+table)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func issue(t *testing.T, s *Store) Link {
	t.Helper()
	link, err := s.Issue(context.Background(), Reference{Recipient: " Synthetic@Example.Invalid ", GroupID: 7, APITemplateID: 11, LogID: 17, ItemID: 19, Provenance: "api"})
	if err != nil {
		t.Fatal(err)
	}
	return link
}
