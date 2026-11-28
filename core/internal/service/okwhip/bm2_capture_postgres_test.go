package okwhip

import (
	"context"
	"os"
	"testing"

	"billionmail-core/internal/service/okwhip/webhook"
)

func TestBM2BM1QueueSnapshotPostgres(t *testing.T) {
	if os.Getenv("BM2_TEST_POSTGRES") != "true" {
		t.Skip("set BM2_TEST_POSTGRES=true for isolated local fixture")
	}
	t.Setenv("BM1_TEST_POSTGRES", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM2_ENABLED", "true")
	db, _ := postgresFixture(t)
	ctx := context.Background()
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	count := func(q string) int {
		t.Helper()
		n, err := db.GetCount(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	exec(`CREATE TABLE api_templates(id INT PRIMARY KEY,group_id INT)`)
	exec(`INSERT INTO api_templates VALUES (1,7)`)
	for _, q := range webhook.SchemaStatements() {
		exec(q)
	}
	message := sampleMessage()
	ids, duplicate, err := Enqueue(ctx, PostgresStore{DB: db}, message)
	if err != nil || duplicate || ids.LogID == 0 {
		t.Fatalf("queue: %+v %v %v", ids, duplicate, err)
	}
	row, err := db.GetOne(ctx, `SELECT * FROM okwhip_webhook_api_refs WHERE log_id=?`, ids.LogID)
	if err != nil || row["message_id"].String() != message.MessageID || row["external_id"].String() != message.ExternalID || row["group_id"].Int() != 7 {
		t.Fatalf("snapshot: %v %v", row, err)
	}
	again, duplicate, err := Enqueue(ctx, PostgresStore{DB: db}, message)
	if err != nil || !duplicate || again.LogID != ids.LogID || count(`SELECT COUNT(*) FROM okwhip_webhook_api_refs`) != 1 {
		t.Fatal("BM1 idempotency changed")
	}
	message.ExternalID = "rollback-synthetic"
	message.MessageID = "rollback@example.invalid"
	failed, _, err := Enqueue(ctx, failingStore{PostgresStore{DB: db}}, message)
	if err == nil || failed.LogID != 0 || count(`SELECT COUNT(*) FROM api_mail_logs`) != 1 || count(`SELECT COUNT(*) FROM okwhip_webhook_api_refs`) != 1 {
		t.Fatalf("BM1 rollback leaked snapshot: %+v %v", failed, err)
	}
	exec(`ALTER TABLE okwhip_webhook_api_refs RENAME TO unavailable_api_refs`)
	message.ExternalID = "capture-failure-synthetic"
	failed, _, err = Enqueue(ctx, PostgresStore{DB: db}, message)
	if err == nil || failed.LogID != 0 || count(`SELECT COUNT(*) FROM api_mail_logs`) != 1 {
		t.Fatal("capture failure allowed queue to commit")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_BM2_ENABLED", "false")
	message.ExternalID = "off-synthetic"
	accepted, duplicate, err := Enqueue(ctx, PostgresStore{DB: db}, message)
	if err != nil || duplicate || accepted.LogID == 0 || count(`SELECT COUNT(*) FROM unavailable_api_refs`) != 1 {
		t.Fatalf("BM2 off changed BM1: %+v %v", accepted, err)
	}
}
