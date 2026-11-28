package maillog_stat

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/webhook"
	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

func TestBM2ParserCapturePostgres(t *testing.T) {
	if os.Getenv("BM2_TEST_POSTGRES") != "true" {
		t.Skip("set BM2_TEST_POSTGRES=true for isolated local fixture")
	}
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("bm2_parser_capture_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	node.Namespace = schema
	if err = gdb.SetConfig(gdb.Config{"default": {node}}); err != nil {
		t.Fatal(err)
	}
	db := g.DB()
	t.Cleanup(func() {
		_ = db.Close(ctx)
		_, _ = admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`)
		_ = admin.Close(ctx)
	})
	execute := func(query string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(query string) int {
		t.Helper()
		n, err := db.GetCount(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, q := range []string{
		`CREATE TABLE bm_options(name TEXT PRIMARY KEY,value TEXT)`,
		`INSERT INTO bm_options VALUES ('last_maillog_time_millis','1000')`,
		`CREATE TABLE mailstat_send_mails(postfix_message_id TEXT PRIMARY KEY,log_time_millis BIGINT,status TEXT,recipient TEXT,mail_provider TEXT,delay REAL,delays TEXT,dsn TEXT,relay TEXT,description TEXT)`,
		`CREATE TABLE mailstat_message_ids(postfix_message_id TEXT PRIMARY KEY,log_time_millis BIGINT,message_id TEXT)`,
	} {
		execute(q)
	}
	for _, q := range webhook.SchemaStatements() {
		execute(q)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_BM2_ENABLED", "true")
	records := func(withMapping bool) <-chan MailRecorfContract {
		ch := make(chan MailRecorfContract, 3)
		// Reverse parser order: the latest state arrives first.
		ch <- &MailSendRecord{MailRecord: MailRecord{PostfixMessageID: "Q1", LogTimeMillis: 3000}, Recipient: "buyer@example.invalid", Status: "sent", Dsn: "2.0.0"}
		ch <- &MailSendRecord{MailRecord: MailRecord{PostfixMessageID: "Q1", LogTimeMillis: 2000}, Recipient: "buyer@example.invalid", Status: "deferred", Dsn: "4.0.0"}
		if withMapping {
			ch <- &MailMessageID{MailRecord: MailRecord{PostfixMessageID: "Q1", LogTimeMillis: 1500}, MessageID: "rfc-id@example.invalid"}
		}
		close(ch)
		return ch
	}
	ms := &MaillogStat{}
	sentinel := errors.New("synthetic capture unavailable")
	checked := false
	fail := func(_ context.Context, observations []webhook.DeliveryObservation, mappings []webhook.MessageMapping) error {
		checked = true
		if len(observations) != 2 || observations[0].Status != "sent" || observations[1].Status != "deferred" || len(mappings) != 1 {
			t.Fatalf("capture after collapse: %+v %+v", observations, mappings)
		}
		return sentinel
	}
	if err := ms.saveAnalysis(ctx, records(true), fail); !errors.Is(err, sentinel) {
		t.Fatalf("capture error lost: %v", err)
	}
	if !checked || GetLastMaillogTimeMillis() != 1000 || count(`SELECT COUNT(*) FROM mailstat_send_mails`) != 0 {
		t.Fatal("failure advanced watermark or old stat state")
	}
	store := webhook.NewStore(db)
	if err := ms.saveAnalysis(ctx, records(false), store.CaptureLogBatch); err != nil {
		t.Fatal(err)
	}
	if count(`SELECT COUNT(*) FROM okwhip_webhook_source`) != 2 || count(`SELECT COUNT(*) FROM mailstat_send_mails`) != 1 || GetLastMaillogTimeMillis() != 3000 {
		t.Fatal("states not preserved before collapse/watermark")
	}
	if err := ms.saveAnalysis(ctx, records(true), store.CaptureLogBatch); err != nil {
		t.Fatal(err)
	}
	if count(`SELECT COUNT(*) FROM okwhip_webhook_source`) != 2 || count(`SELECT COUNT(*) FROM okwhip_webhook_mappings`) != 1 {
		t.Fatal("replay or late mapping lost")
	}
	execute(`ALTER TABLE okwhip_webhook_source RENAME TO unavailable_source`)
	t.Setenv("BILLIONMAIL_OKWHIP_BM2_ENABLED", "false")
	if err := ms.saveAnalysis(ctx, records(true), func(context.Context, []webhook.DeliveryObservation, []webhook.MessageMapping) error {
		t.Fatal("off path invoked capture")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if count(`SELECT COUNT(*) FROM unavailable_source`) != 2 {
		t.Fatal("off path wrote BM2")
	}
}
