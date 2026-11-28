package suppression

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

func u1Fixture(t *testing.T) *Store {
	t.Helper()
	if os.Getenv("U1_TEST_POSTGRES") != "true" {
		t.Skip("set U1_TEST_POSTGRES=true for isolated local PostgreSQL")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	ctx := context.Background()
	config := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(config)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("u1_store_%d", time.Now().UnixNano())
	u1Exec(t, admin, `CREATE SCHEMA "`+schema+`"`)
	config.Namespace = schema
	db, err := gdb.New(config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Close(ctx)
		_, err := admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`)
		if err != nil {
			t.Error(err)
		}
		_ = admin.Close(ctx)
	})
	for repeat := 0; repeat < 2; repeat++ {
		for _, statement := range SchemaStatements() {
			u1Exec(t, db, statement)
		}
	}
	return NewStore(db)
}

func u1Exec(t *testing.T, db gdb.DB, query string, args ...interface{}) {
	t.Helper()
	if _, err := db.Exec(context.Background(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func u1Count(t *testing.T, db gdb.DB, table string) int {
	t.Helper()
	count, err := db.GetCount(context.Background(), "SELECT COUNT(*) FROM "+table)
	if err != nil {
		t.Fatal(err)
	}
	return count
}

func u1Add(t *testing.T, store *Store, kind, value, key string) Entry {
	t.Helper()
	entry, err := store.Add(context.Background(), Input{Kind: kind, Value: value, Reason: "manual", Source: "admin"}, Actor{ID: 1, IdempotencyKey: key})
	if err != nil {
		t.Fatal(err)
	}
	return entry
}
