package okwhip

import (
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func TestU1PostgresQueueAtomicityAndDedup(t *testing.T) {
	db, _ := postgresFixture(t)
	ctx := context.Background()
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM2_ENABLED", "false")
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(table string) int {
		t.Helper()
		n, err := db.GetCount(ctx, "SELECT COUNT(*) FROM "+table)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, q := range suppression.SchemaStatements() {
		exec(q)
	}
	exec(`CREATE TABLE bm_contacts(email TEXT PRIMARY KEY)`)
	store := PostgresStore{DB: db, Prepare: func(ctx context.Context, tx gdb.TX) error {
		_, err := tx.Exec(`INSERT INTO bm_contacts VALUES (?)`, "Allowed@Example.invalid")
		return err
	}}
	message := sampleMessage()
	message.Recipient = "Allowed@Example.invalid"
	ids, duplicate, err := Enqueue(ctx, store, message)
	if err != nil || duplicate || ids.LogID == 0 || count("bm_contacts") != 1 {
		t.Fatalf("allowed: %+v %v %v", ids, duplicate, err)
	}
	exec(`INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES ('domain','example.invalid','test','synthetic',0,0,'fixture')`)
	again, duplicate, err := Enqueue(ctx, store, message)
	if err != nil || !duplicate || again.LogID != ids.LogID {
		t.Fatalf("duplicate after ban: %+v %v %v", again, duplicate, err)
	}
	message.ExternalID = "new-blocked"
	if _, _, err = Enqueue(ctx, store, message); !suppression.IsSuppressed(err) {
		t.Fatalf("blocked: %v", err)
	}
	if count("api_mail_logs") != 1 || count("bm_contacts") != 1 {
		t.Fatal("blocked submission wrote rows")
	}
	exec(`DELETE FROM okwhip_suppressions`)
	message.ExternalID = "rollback"
	failing := store
	failing.Prepare = func(ctx context.Context, tx gdb.TX) error {
		if _, err := tx.Exec(`INSERT INTO bm_contacts VALUES ('rollback@example.invalid')`); err != nil {
			return err
		}
		return errors.New("synthetic after contact")
	}
	if _, _, err = Enqueue(ctx, failing, message); err == nil {
		t.Fatal("expected prepare error")
	}
	if count("api_mail_logs") != 1 || count("bm_contacts") != 1 {
		t.Fatal("contact escaped failed queue transaction")
	}
	message.ExternalID = "mapping-rollback"
	mappingFailure := failingStore{PostgresStore{DB: db, Prepare: func(ctx context.Context, tx gdb.TX) error {
		_, err := tx.Exec(`INSERT INTO bm_contacts VALUES ('mapping-rollback@example.invalid')`)
		return err
	}}}
	if _, _, err = Enqueue(ctx, mappingFailure, message); err == nil {
		t.Fatal("expected post-queue mapping failure")
	}
	if count("api_mail_logs") != 1 || count("bm_contacts") != 1 {
		t.Fatal("mapping failure leaked contact/queue rows")
	}
	exec(`ALTER TABLE okwhip_suppressions RENAME TO unavailable_suppressions`)
	var lookup *suppression.LookupError
	if _, _, err = Enqueue(ctx, store, message); !errors.As(err, &lookup) {
		t.Fatalf("lookup: %v", err)
	}
	if count("api_mail_logs") != 1 || count("bm_contacts") != 1 {
		t.Fatal("lookup failure wrote rows")
	}
	exec(`ALTER TABLE unavailable_suppressions RENAME TO okwhip_suppressions`)
	// Off does not touch the unavailable U1 table and retains original BM1 IDs.
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "false")
	exec(`DROP TABLE okwhip_suppressions`)
	if _, _, err = Enqueue(ctx, PostgresStore{DB: db}, message); err != nil {
		t.Fatal(err)
	}
}

func TestU1PostgresQueueAndAddSerialize(t *testing.T) {
	db, other := postgresFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM2_ENABLED", "false")
	for _, q := range suppression.SchemaStatements() {
		if _, err := db.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	entered, release := make(chan struct{}), make(chan struct{})
	store := PostgresStore{DB: db, Prepare: func(context.Context, gdb.TX) error {
		close(entered)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
	message := sampleMessage()
	queued := make(chan error, 1)
	go func() { _, _, err := Enqueue(ctx, store, message); queued <- err }()
	<-entered
	added := make(chan error, 1)
	go func() {
		_, err := suppression.NewStore(other).Add(ctx, suppression.Input{Kind: "email", Value: message.Recipient, Reason: "test", Source: "fixture"}, suppression.Actor{ID: 1, IdempotencyKey: "queue-race-add"})
		added <- err
	}()
	// The mutation must wait for the queue transaction's shared lock, rather
	// than insert a ban between the check and the contact/queue commit.
	select {
	case err := <-added:
		t.Fatalf("add passed held queue lock: %v", err)
	case <-time.After(120 * time.Millisecond):
	}
	close(release)
	if err := <-queued; err != nil {
		t.Fatal(err)
	}
	if err := <-added; err != nil {
		t.Fatal(err)
	}
	message.ExternalID = "after-add"
	if _, _, err := Enqueue(ctx, PostgresStore{DB: db}, message); !suppression.IsSuppressed(err) {
		t.Fatalf("post-add: %v", err)
	}
	n, err := db.GetCount(ctx, `SELECT COUNT(*) FROM api_mail_logs`)
	if err != nil || n != 1 {
		t.Fatalf("rows=%d err=%v", n, err)
	}
}
