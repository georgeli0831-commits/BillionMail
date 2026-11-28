package webhook

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

func storeFixture(t *testing.T) (*Store, *Store) {
	t.Helper()
	if os.Getenv("BM2_TEST_POSTGRES") != "true" {
		t.Skip("set BM2_TEST_POSTGRES=true for the isolated local PostgreSQL fixture")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_BM2_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_WEBHOOK_EVENTS", "sent,deferred,bounced,unsubscribed")
	ctx := context.Background()
	config := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(config)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("bm2_store_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	config.Namespace = schema
	db, err := gdb.New(config)
	if err != nil {
		t.Fatal(err)
	}
	other, err := gdb.New(config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Close(ctx)
		_ = other.Close(ctx)
		_, _ = admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`)
		_ = admin.Close(ctx)
	})
	for _, statement := range []string{
		`CREATE TABLE api_templates(id INTEGER PRIMARY KEY,group_id INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE api_mail_logs(id SERIAL PRIMARY KEY,api_id INTEGER NOT NULL,recipient TEXT NOT NULL,message_id TEXT NOT NULL)`,
		`CREATE TABLE mailstat_message_ids(postfix_message_id TEXT PRIMARY KEY,message_id TEXT NOT NULL)`,
		`CREATE TABLE bm_contact_groups(id INTEGER PRIMARY KEY,name TEXT NOT NULL)`,
		`CREATE TABLE bm_contacts(id SERIAL PRIMARY KEY,email TEXT NOT NULL,group_id INTEGER,active INTEGER NOT NULL DEFAULT 1)`,
	} {
		mustExec(t, db, statement)
	}
	for repeat := 0; repeat < 2; repeat++ {
		for _, statement := range SchemaStatements() {
			mustExec(t, db, statement)
		}
	}
	return NewStore(db), NewStore(other)
}

func mustExec(t *testing.T, db gdb.DB, query string, args ...interface{}) {
	t.Helper()
	if _, err := db.Exec(context.Background(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func tableCount(t *testing.T, db gdb.DB, table string) int {
	t.Helper()
	count, err := db.GetCount(context.Background(), "SELECT COUNT(*) FROM "+table)
	if err != nil {
		t.Fatal(err)
	}
	return count
}

func sampleObservation(queue, status string, now time.Time) DeliveryObservation {
	return DeliveryObservation{QueueID: queue, Status: status, Recipient: "synthetic@example.invalid", DSNStatus: "2.0.0", Diagnostic: "synthetic fixture", OccurredAt: now}
}

func addAPIRef(t *testing.T, store *Store, logID int64, message string) {
	t.Helper()
	if err := store.DB.Transaction(context.Background(), func(ctx context.Context, tx gdb.TX) error {
		return SnapshotAPIRefTx(ctx, tx, APIRef{LogID: logID, APITemplateID: 1, GroupID: 1, MessageID: message, Recipient: "synthetic@example.invalid"})
	}); err != nil {
		t.Fatal(err)
	}
}
