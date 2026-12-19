package mailhealth

import (
	"billionmail-core/internal/service/okwhip/outreachpolicy"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"context"
	"encoding/base64"
	"fmt"
	"github.com/gogf/gf/v2/database/gdb"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAliLockedWithoutSession(t *testing.T) {
	ctx := context.Background()
	for _, id := range []int64{0, 1} {
		if _, err := CheckMailbox(ctx, nil, id, Account{}); err == nil {
			t.Fatal("probe accepted without database")
		}
		if _, err := SyncReplies(ctx, nil, id, Account{}); err == nil {
			t.Fatal("sync accepted without database")
		}
	}
}

// Real Postgres, synthetic addresses, no network operations.
func TestAliReplyLedger(t *testing.T) {
	if os.Getenv("BM1_TEST_POSTGRES") != "true" {
		t.Skip("needs isolated fixture")
	}
	ctx := context.Background()
	t.Setenv(outreachsmtp.KeyEnv, base64.StdEncoding.EncodeToString([]byte(strings.Repeat("q", 32))))
	port := os.Getenv("BILLIONMAIL_TEST_POSTGRES_PORT")
	if port == "" {
		port = "25439"
	}
	cfg := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: port, User: "bm1_fixture", Name: "bm1_fixture", Pass: "synthetic-bm1-local-only"}
	admin, err := gdb.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	cfg.Namespace = fmt.Sprintf("ali_fixture_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+cfg.Namespace); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec(ctx, "DROP SCHEMA "+cfg.Namespace+" CASCADE")
	db, err := gdb.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	for _, q := range SchemaStatements() {
		if _, err = db.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	const box = "alice@okwhiptrade.com"
	in := Mailbox{Provider: outreachsmtp.ProviderAliyun, Email: box, Name: "Alice", Password: "simple123TEST432", Limits: outreachpolicy.DefaultLimits()}
	if _, err := Save(ctx, db, 1, in); err != nil {
		t.Fatal(err)
	}
	in.Active = true
	if _, err := Save(ctx, db, 1, in); err == nil {
		t.Fatal("delivery enabled")
	}
	in.Active = false
	in.Provider = "gmail"
	if _, err := Save(ctx, db, 1, in); err == nil {
		t.Fatal("provider changed in place")
	}
	in.Provider = "aliyun"
	in.Password = ""
	if _, err := Save(ctx, db, 1, in); err != nil {
		t.Fatal("cannot keep original credential")
	}
	x, err := db.GetValue(ctx, "SELECT credential FROM okwhip_outreach_mailboxes WHERE email=?", box)
	if err != nil {
		t.Fatal(err)
	}
	if outreachsmtp.ProviderOf(x.String()) != "aliyun" {
		t.Fatal("not provider bound")
	}
	for _, state := range []string{"accepted", "unknown", "sending", "rejected"} {
		if _, err := db.Exec(ctx, `INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,evidence,actor) VALUES(?,'buyer@example.org','example.org',?,1,1,?,'{}',1)`, state, box, state); err != nil {
			t.Fatal(err)
		}
	}
	inbox := outreachsmtp.Inbox{Scanned: 6, Candidates: []outreachsmtp.ReplyCandidate{
		{Reference: "unknown", Sender: "buyer@example.org"}, {Reference: "rejected", Sender: "buyer@example.org"},
		{Reference: "sending", Sender: "buyer@example.org"}, {Reference: "accepted", Sender: "other@example.org"},
	}}
	if _, err := matchReplies(ctx, db, 1, box, "outdated-key", inbox); err == nil {
		t.Fatal("stale account")
	}
	for _, want := range []int{0, 1, 0} {
		got, err := matchReplies(ctx, db, 1, box, x.String(), inbox)
		if err != nil || got.Matched != want || got.Scanned != 6 {
			t.Fatal(got, err)
		}
		inbox.Candidates = append(inbox.Candidates, outreachsmtp.ReplyCandidate{Reference: "accepted", Sender: "buyer@example.org"})
	}
}
