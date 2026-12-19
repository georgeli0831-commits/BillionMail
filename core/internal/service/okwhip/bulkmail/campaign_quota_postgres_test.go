package bulkmail

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/mailprovider"
	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

func TestCampaignQuotaWithoutProviderHeaders(t *testing.T) {
	if os.Getenv("BM1_TEST_POSTGRES") != "true" {
		t.Skip("isolated local PostgreSQL required")
	}
	ctx := context.Background()
	port := os.Getenv("BILLIONMAIL_TEST_POSTGRES_PORT")
	if port == "" {
		port = "25439"
	}
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: port, User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	node.Namespace = fmt.Sprintf("campaign_quota_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+node.Namespace); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(ctx, "DROP SCHEMA "+node.Namespace+" CASCADE")
	db, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, query := range append(mailprovider.SchemaStatements(), CampaignSchemaStatements()...) {
		exec(query)
	}
	exec(`CREATE TABLE recipient_info (id BIGINT PRIMARY KEY, task_id BIGINT, is_sent INT)`)
	now := time.Now().UTC()
	budget := func(n int) error {
		return db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
			return campaignBudget(ctx, tx, n, now)
		})
	}
	if err := budget(50); err != nil {
		t.Fatalf("50th slot rejected: %v", err)
	}
	if err := budget(51); !errors.Is(err, ErrCampaignBudget) {
		t.Fatalf("51st slot allowed: %v", err)
	}

	// A pre-upgrade task with 80 pending rows must be able to drain without
	// allowing any more reservations. Successful attempts still marked as
	// pending are counted once. Separate generic HTTPS mail is out of scope.
	exec(`INSERT INTO okwhip_bulk_campaigns VALUES (1,1,1,1,'fixture','fixture',80,'{}')`)
	exec(`INSERT INTO recipient_info SELECT i,1,0 FROM generate_series(1,80) AS i`)
	exec(`INSERT INTO okwhip_bulk_campaign_recipients SELECT i||'@fixture.invalid',1,i FROM generate_series(1,80) AS i`)
	if err := budget(1); !errors.Is(err, ErrCampaignBudget) {
		t.Fatalf("new reservation allowed alongside old queue: %v", err)
	}
	exec(`INSERT INTO okwhip_bulk_ab_runs (id,owner_id,idempotency_key,request_hash,consent_reference,created_at,expires_at,content)
 VALUES (1,1,'fixture','fixture','fixture',1,2,'{}')`)
	exec(`INSERT INTO okwhip_bulk_ab_members VALUES (1,1,'ab@fixture.invalid')`)
	exec(`INSERT INTO okwhip_bulk_ab_tasks VALUES (1,'A',2,'fixture','{}')`)
	exec(`INSERT INTO okwhip_bulk_ab_recipients VALUES (1,'A',1,'ab@fixture.invalid',2,81)`)
	exec(`INSERT INTO okwhip_mail_https_dispatch (dispatch_key,message_id,state,created_at,updated_at)
 SELECT 'campaign:1:'||i,'fixture',CASE i WHEN 47 THEN 'sending' WHEN 48 THEN 'unknown'
 WHEN 49 THEN 'reserved' WHEN 50 THEN 'rejected' ELSE 'accepted' END,1,? FROM generate_series(1,50) AS i`, now.Unix())
	exec(`INSERT INTO okwhip_mail_https_dispatch (dispatch_key,message_id,state,created_at,updated_at)
 VALUES ('campaign:2:81','ab','accepted',1,?),('campaign:3:82','generic','accepted',1,?)`, now.Unix(), now.Unix())
	// Exactly one of two independent workers can claim the last slot. This
	// simulates the ledger transition made by begin() before committing.
	claim := func(key string) error {
		return db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
			if err := CheckCampaignDispatchLimit(ctx, tx, key); err != nil {
				return err
			}
			_, err := tx.Exec(`UPDATE okwhip_mail_https_dispatch SET state='sending' WHERE dispatch_key=?`, key)
			return err
		})
	}
	results := make(chan error, 2)
	for _, key := range []string{"campaign:1:49", "campaign:1:50"} {
		go func() { results <- claim(key) }()
	}
	first, second := <-results, <-results
	if first == nil {
		first, second = second, first
	}
	var limit *mailprovider.LimitError
	if second != nil || !errors.As(first, &limit) || limit.Kind != "daily_quota_reserved" ||
		!limit.RetryAt.Equal(now.Truncate(24*time.Hour).AddDate(0, 0, 1)) {
		t.Fatalf("expected one daily hold and one admission: %v / %v", first, second)
	}
	check := func(key string) error {
		return db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
			return CheckCampaignDispatchLimit(ctx, tx, key)
		})
	}
	if err := check("campaign:1:48"); err != nil {
		t.Fatalf("uncertain replay consumed another slot: %v", err)
	}
	exec(`UPDATE okwhip_mail_https_dispatch SET updated_at=? WHERE dispatch_key='campaign:1:48'`, now.Truncate(24*time.Hour).Unix()-1)
	if err := check("campaign:1:48"); err != nil {
		t.Fatalf("cross-day replay blocked: %v", err)
	}
	if err := check("campaign:1:51"); !mailprovider.IsLimit(err) {
		t.Fatalf("cross-day replay left its slot unreserved: %v", err)
	}
}
