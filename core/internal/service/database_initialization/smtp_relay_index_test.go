package database_initialization

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

func TestRelayDomainUniqueIndexPostgres(t *testing.T) {
	if os.Getenv("RELAY_INDEX_TEST_POSTGRES") != "true" {
		t.Skip("set RELAY_INDEX_TEST_POSTGRES=true under the shared PostgreSQL fixture lease")
	}
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	// The production existence check deliberately targets public. Use a fresh
	// disposable database rather than touching the shared fixture's public tables.
	database := fmt.Sprintf("relay_index_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, `CREATE DATABASE "`+database+`"`); err != nil {
		_ = admin.Close(ctx)
		t.Fatal("create isolated relay-index database:", err)
	}
	previous := gdb.GetConfig("default")
	node.Name = database
	var db gdb.DB
	t.Cleanup(func() {
		if db != nil {
			_ = db.Close(ctx)
		}
		if err := gdb.SetConfigGroup("default", previous); err != nil {
			t.Error(err)
		}
		if _, err := admin.Exec(ctx, `DROP DATABASE "`+database+`"`); err != nil {
			t.Error("drop own relay-index database:", err)
		}
		_ = admin.Close(ctx)
	})
	if err = gdb.SetConfigGroup("default", gdb.ConfigGroup{node}); err != nil {
		t.Fatal(err)
	}
	db = g.DB()
	execute := func(t *testing.T, query string) {
		t.Helper()
		if _, err := db.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	execute(t, `CREATE TABLE bm_relay_domain_mapping(id BIGSERIAL PRIMARY KEY, relay_id BIGINT NOT NULL, sender_domain VARCHAR(255) NOT NULL, create_time INT NOT NULL DEFAULT 0)`)
	verifyUniqueIndex := func(t *testing.T) {
		t.Helper()
		row, err := db.GetOne(ctx, `SELECT i.indisunique, pg_get_indexdef(i.indexrelid) AS definition FROM pg_index i JOIN pg_class c ON c.oid=i.indexrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname='uk_relay_domain'`)
		if err != nil || row.IsEmpty() || !row["indisunique"].Bool() {
			t.Fatal("relay mapping unique index was not created:", err)
		}
		var count int
		count, err = db.GetCount(ctx, `SELECT COUNT(*) FROM pg_indexes WHERE schemaname='public' AND tablename='bm_relay_domain_mapping' AND indexname='uk_relay_domain' AND indexdef LIKE '%(relay_id, sender_domain)%'`)
		if err != nil || count != 1 {
			t.Fatal("unique index must cover the relay/domain pair:", err)
		}
	}
	t.Run("fresh_empty_schema", func(t *testing.T) {
		if err := cleanupAndIndexRelayDomainMapping(ctx); err != nil {
			t.Fatal("fresh schema initialization failed:", err)
		}
		verifyUniqueIndex(t)
	})
	t.Run("unrelated_same_named_index", func(t *testing.T) {
		execute(t, `DROP INDEX public.uk_relay_domain`)
		execute(t, `CREATE SCHEMA unrelated_fixture`)
		execute(t, `CREATE TABLE unrelated_fixture.other_mapping(id INT)`)
		execute(t, `CREATE INDEX uk_relay_domain ON unrelated_fixture.other_mapping(id)`)
		if err := cleanupAndIndexRelayDomainMapping(ctx); err != nil {
			t.Fatal("unrelated schema index prevented intended index creation:", err)
		}
		verifyUniqueIndex(t)
		execute(t, `DROP SCHEMA unrelated_fixture CASCADE`)
	})
	if t.Failed() {
		return
	}
	t.Run("existing_index_idempotent", func(t *testing.T) {
		execute(t, `INSERT INTO bm_relay_domain_mapping(relay_id,sender_domain) VALUES (7,'alpha.example.invalid')`)
		for repeat := 0; repeat < 2; repeat++ {
			if err := cleanupAndIndexRelayDomainMapping(ctx); err != nil {
				t.Fatal("existing index rerun failed:", err)
			}
		}
		verifyUniqueIndex(t)
		count, err := db.GetCount(ctx, `SELECT COUNT(*) FROM bm_relay_domain_mapping`)
		if err != nil || count != 1 {
			t.Fatal("idempotent rerun changed existing mappings:", err)
		}
	})
	t.Run("legacy_duplicate_cleanup", func(t *testing.T) {
		execute(t, `DROP INDEX uk_relay_domain`)
		execute(t, `TRUNCATE bm_relay_domain_mapping RESTART IDENTITY`)
		execute(t, `INSERT INTO bm_relay_domain_mapping(relay_id,sender_domain) VALUES (7,'alpha.example.invalid'),(7,'alpha.example.invalid'),(8,'alpha.example.invalid'),(7,'beta.example.invalid')`)
		if err := cleanupAndIndexRelayDomainMapping(ctx); err != nil {
			t.Fatal("legacy duplicate cleanup failed:", err)
		}
		verifyUniqueIndex(t)
		rows, err := db.GetAll(ctx, `SELECT id FROM bm_relay_domain_mapping ORDER BY id`)
		if err != nil || len(rows) != 3 || rows[0]["id"].Int() != 1 || rows[1]["id"].Int() != 3 || rows[2]["id"].Int() != 4 {
			t.Fatal("cleanup must keep the first identical pair and distinct pairs:", err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO bm_relay_domain_mapping(relay_id,sender_domain) VALUES (7,'alpha.example.invalid')`); err == nil {
			t.Fatal("duplicate relay/domain pair must be rejected by the actual unique index")
		}
		if err := cleanupAndIndexRelayDomainMapping(ctx); err != nil {
			t.Fatal("rerun after cleanup/index creation must succeed:", err)
		}
	})
	t.Run("legacy_rename_preserves_rows_and_existing_backup", func(t *testing.T) {
		execute(t, `CREATE TABLE bm_relay(id INT PRIMARY KEY)`)
		execute(t, `INSERT INTO bm_relay VALUES(11)`)
		if err := RenameRelayTable(ctx); err != nil {
			t.Fatal("existing legacy table with no backup must be renamed:", err)
		}
		if checkTableExists(ctx, "bm_relay") || !checkTableExists(ctx, "bm_relay_old") {
			t.Fatal("legacy rename did not preserve the original table as backup")
		}
		value, err := db.GetValue(ctx, `SELECT id FROM bm_relay_old`)
		if err != nil || value.Int() != 11 {
			t.Fatal("legacy rows changed during rename:", err)
		}
		execute(t, `CREATE TABLE bm_relay(id INT PRIMARY KEY)`)
		execute(t, `INSERT INTO bm_relay VALUES(22)`)
		if err := RenameRelayTable(ctx); err == nil {
			t.Fatal("existing backup must block a second rename")
		}
		backup, err := db.GetValue(ctx, `SELECT id FROM bm_relay_old`)
		if err != nil || backup.Int() != 11 {
			t.Fatal("existing backup was overwritten:", err)
		}
		current, err := db.GetValue(ctx, `SELECT id FROM bm_relay`)
		if err != nil || current.Int() != 22 {
			t.Fatal("second source table was changed:", err)
		}
	})
}
