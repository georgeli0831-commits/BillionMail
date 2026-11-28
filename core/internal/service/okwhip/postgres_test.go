package okwhip

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

func postgresFixture(t *testing.T) (gdb.DB, gdb.DB) {
	t.Helper()
	if os.Getenv("BM1_TEST_POSTGRES") != "true" {
		t.Skip("set BM1_TEST_POSTGRES=true for the isolated local PostgreSQL fixture")
	}
	ctx := context.Background()
	config := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(config)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("bm1_queue_%d", time.Now().UnixNano())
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
	if _, err = db.Exec(ctx, `CREATE TABLE api_mail_logs(id SERIAL PRIMARY KEY,api_id INTEGER NOT NULL,
 recipient TEXT NOT NULL,message_id TEXT NOT NULL,addresser TEXT NOT NULL,status SMALLINT NOT NULL,
 error_message TEXT,send_time INTEGER NOT NULL,create_time INTEGER NOT NULL,attribs JSONB)`); err != nil {
		t.Fatal(err)
	}
	for repeat := 0; repeat < 2; repeat++ {
		for _, sql := range SchemaStatements() {
			if _, err = db.Exec(ctx, sql); err != nil {
				t.Fatal(err)
			}
		}
	}
	return db, other
}

func TestPostgresConcurrentDeduplication(t *testing.T) {
	db, other := postgresFixture(t)
	ctx := context.Background()
	message := sampleMessage()
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			store := PostgresStore{DB: db}
			if i%2 == 1 {
				store.DB = other
			}
			ids, duplicate, err := Enqueue(ctx, store, message)
			if err != nil || ids.LogID == 0 || ids.MessageID != message.MessageID {
				t.Errorf("queue: %+v %v", ids, err)
			}
			if !duplicate && err == nil {
				accepted.Add(1)
			}
		}(i)
	}
	wg.Wait()
	count, err := db.GetCount(ctx, "SELECT COUNT(*) FROM api_mail_logs")
	if err != nil || count != 1 || accepted.Load() != 1 {
		t.Fatalf("queued=%d accepted=%d err=%v", count, accepted.Load(), err)
	}
	row, err := db.GetOne(ctx, "SELECT key_fingerprint,external_id FROM okwhip_send_ids")
	if err != nil || row["key_fingerprint"].String() != KeyFingerprint("synthetic-key") {
		t.Fatal("fingerprint was not stored")
	}
	message.Now = message.Now.Add(IdempotencyWindow + time.Second)
	message.MessageID = "after-window@example.invalid"
	if _, duplicate, err := Enqueue(ctx, PostgresStore{DB: db}, message); err != nil || duplicate {
		t.Fatalf("expired: duplicate=%v err=%v", duplicate, err)
	}
	message.KeyFingerprint = KeyFingerprint("other-key")
	if _, duplicate, err := Enqueue(ctx, PostgresStore{DB: db}, message); err != nil || duplicate {
		t.Fatal("API key scopes mixed")
	}
	count, _ = db.GetCount(ctx, "SELECT COUNT(*) FROM api_mail_logs")
	if count != 3 {
		t.Fatalf("queued=%d", count)
	}
}

type rememberFailure struct{ QueueTransaction }

func (rememberFailure) Remember(string, string, Identifiers, time.Time) error {
	return errors.New("synthetic rollback after log insert")
}

type failingStore struct{ PostgresStore }

func (s failingStore) WithKey(ctx context.Context, key, id string, run func(QueueTransaction) error) error {
	return s.PostgresStore.WithKey(ctx, key, id, func(tx QueueTransaction) error { return run(rememberFailure{tx}) })
}
func TestPostgresMappingFailureRollsBackLog(t *testing.T) {
	db, _ := postgresFixture(t)
	ids, _, err := Enqueue(context.Background(), failingStore{PostgresStore{DB: db}}, sampleMessage())
	if err == nil || ids.LogID != 0 {
		t.Fatal("failed transaction reported accepted")
	}
	count, _ := db.GetCount(context.Background(), "SELECT COUNT(*) FROM api_mail_logs")
	if count != 0 {
		t.Fatal("log escaped rollback")
	}
}
