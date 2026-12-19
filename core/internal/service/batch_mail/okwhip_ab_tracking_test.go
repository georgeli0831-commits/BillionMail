package batch_mail

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/abtracking"
	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/mailprovider"
	"github.com/gogf/gf/v2/frame/g"
)

func TestInboxABTrackingStoragePostgres(t *testing.T) {
	db := u2OutboundDB(t)
	ctx := context.Background()
	for _, statement := range mailprovider.SchemaStatements() {
		dispatchExec(t, db, statement)
	}
	for _, statement := range bulkmail.CampaignSchemaStatements() {
		dispatchExec(t, db, statement)
	}
	dispatchExec(t, db, `INSERT INTO okwhip_bulk_ab_runs
 (id,owner_id,idempotency_key,request_hash,consent_reference,created_at,expires_at,content)
 VALUES (1,1,'synthetic-test','synthetic','synthetic',1,2,'{}')`)
	dispatchExec(t, db, `INSERT INTO okwhip_bulk_ab_members (run_id,position,email_norm) VALUES (1,1,'lead@example.invalid')`)
	dispatchExec(t, db, `INSERT INTO okwhip_bulk_ab_tasks (run_id,variant,task_id,fingerprint,frozen)
 VALUES (1,'A',10,'synthetic','{}'),(1,'B',11,'synthetic','{}')`)
	dispatchExec(t, db, `INSERT INTO okwhip_bulk_ab_recipients (run_id,variant,position,email_norm,task_id,recipient_id)
 VALUES (1,'A',1,'lead@example.invalid',10,20),(1,'B',1,'lead@example.invalid',11,21)`)

	const unsubscribe = "https://unsubscribe.example.invalid/api/okwhip/unsubscribe?token=synthetic"
	if _, err := abtracking.Issue(ctx, db, unsubscribe, 10, 20); err == nil {
		t.Fatal("A must never receive tracking URLs")
	}
	links, err := abtracking.Issue(ctx, db, unsubscribe, 11, 21)
	if err != nil {
		t.Fatal(err)
	}
	server := g.Server("inbox-ab-tracking-postgres")
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	abtracking.Register(server)
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown() })
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	request := func(link string, code int) {
		t.Helper()
		u, err := url.Parse(link)
		if err != nil {
			t.Fatal(err)
		}
		res, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d%s", server.GetListenedPort(), u.RequestURI()))
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != code || res.Header.Get("Set-Cookie") != "" {
			t.Fatalf("status=%d want %d, or tracking required session", res.StatusCode, code)
		}
		if code == http.StatusFound && res.Header.Get("Location") != abtracking.WholesaleURL {
			t.Fatal("unexpected click destination")
		}
	}
	request(links.Open, http.StatusNotFound)
	key := "campaign:11:21"
	if _, err := mailprovider.ReserveMessageID(ctx, db, key, func() string { return "synthetic@example.invalid" }); err != nil {
		t.Fatal(err)
	}
	request(links.Open, http.StatusNotFound)
	dispatchExec(t, db, "UPDATE okwhip_mail_https_dispatch SET state='accepted' WHERE dispatch_key=?", key)
	request(links.Open, http.StatusOK)
	request(links.Open, http.StatusOK)
	request(links.Click, http.StatusFound)
	seen, err := db.GetValue(ctx, "SELECT COUNT(*) FROM okwhip_inbox_ab_tracking WHERE first_seen_at>0")
	if err != nil || seen.Int() != 2 {
		t.Fatal("expected only the first open and click", err)
	}
	dispatchExec(t, db, "UPDATE okwhip_inbox_ab_tracking SET expires_at=?", time.Now().Add(-time.Minute).Unix())
	request(links.Click, http.StatusNotFound)
}
