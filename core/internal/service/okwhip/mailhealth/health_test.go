package mailhealth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/internal/service/okwhip/outreachpolicy"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

func TestSignedEvents(t *testing.T) {
	t.Setenv(secretEnv, "")
	if PublicRequest("POST", webhookPath) {
		t.Fatal("unconfigured hook exposed")
	}
	key := []byte(strings.Repeat("x", 32))
	t.Setenv(secretEnv, "whsec_"+base64.StdEncoding.EncodeToString(key))
	if !PublicRequest("POST", webhookPath) || PublicRequest("GET", webhookPath) || PublicRequest("POST", webhookPath+"/") {
		t.Fatal("route widened")
	}
	now := time.Now()
	for _, tc := range []struct{ kind, reason, want string }{
		{"email.bounced", "Permanent", "hard_bounce"}, {"email.bounced", "Temporary", "soft_bounce"},
		{"email.bounced", "", "soft_bounce"}, {"email.bounced", "Undetermined", "soft_bounce"},
		{"email.complained", "", "complaint"}, {"email.delivered", "", ""},
	} {
		input := []byte(fmt.Sprintf(`{"type":"%s","data":{"email_id":"fixture_1","bounce":{"type":"%s"}}}`, tc.kind, tc.reason))
		h := http.Header{}
		ts := strconv.FormatInt(now.Unix(), 10)
		h.Set("svix-id", "test")
		h.Set("svix-timestamp", ts)
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte("test." + ts + "."))
		mac.Write(input)
		h.Set("svix-signature", "v1,wrong v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
		e, err := verifyFeedback(h, input, now)
		if err != nil || e.Kind != tc.want || e.Reference != "fixture_1" || e.Line != Resend {
			t.Fatal(tc, err)
		}
		if _, err = verifyFeedback(h, append(input, ' '), now); err == nil {
			t.Fatal("tamper")
		}
		if _, err = verifyFeedback(h, input, now.Add(301*time.Second)); err == nil {
			t.Fatal("expired")
		}
		h.Set("svix-id", "different")
		if _, err = verifyFeedback(h, input, now); err == nil {
			t.Fatal("wrong id")
		}
	}
}

func healthFixture(t *testing.T) (gdb.DB, func(string, ...any)) {
	t.Helper()
	if os.Getenv("BM1_TEST_POSTGRES") != "true" {
		t.Skip("requires isolated PostgreSQL fixture")
	}
	ctx := context.Background()
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	t.Setenv(outreachsmtp.KeyEnv, base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))))
	port := os.Getenv("BILLIONMAIL_TEST_POSTGRES_PORT")
	if port == "" {
		port = "25439"
	}
	cfg := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: port, User: "bm1_fixture", Name: "bm1_fixture", Pass: "synthetic-bm1-local-only"}
	admin, err := gdb.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close(ctx) })
	cfg.Namespace = fmt.Sprintf("health_fixture_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+cfg.Namespace); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Exec(ctx, "DROP SCHEMA "+cfg.Namespace+" CASCADE") })
	db, err := gdb.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close(ctx) })
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, set := range [][]string{suppression.SchemaStatements(), unsubscribe.SchemaStatements(), bulkmail.ConsentSchemaStatements(), bulkmail.CampaignSchemaStatements(), mailprovider.SchemaStatements(), SchemaStatements()} {
		for _, q := range set {
			exec(q)
		}
	}
	return db, exec
}

func TestMailPausesAndRecovery(t *testing.T) {
	ctx := context.Background()
	db, exec := healthFixture(t)
	var err error
	const sender = "demo@example.invalid"
	const ws = "sam@okwhiptrade.com"
	input := Mailbox{Email: ws, Name: "Sam Doe", Active: true, Limits: outreachpolicy.DefaultLimits(), Password: "fixtureOnly12345"}
	if _, err = Save(ctx, db, 1, input); err != nil {
		t.Fatal(err)
	}
	if _, err = Save(ctx, db, 0, input); err == nil {
		t.Fatal("missing actor")
	}
	input.Email = "second@okwhiptrade.com"
	if _, err = Save(ctx, db, 1, input); err != nil {
		t.Fatal(err)
	}
	input.Email = "third@okwhiptrade.com"
	if _, err = Save(ctx, db, 1, input); err == nil {
		t.Fatal("third mailbox accepted")
	}
	now := time.Now().Unix()
	exec(`INSERT INTO okwhip_bulk_campaigns VALUES(1,101,1,?,'test','test',50,'{"sender":{"email":"demo@example.invalid"}}')`, now)
	exec(`INSERT INTO okwhip_bulk_campaign_recipients SELECT 'buyer'||i||'@example.invalid',101,i FROM generate_series(1,50) i`)
	exec(`INSERT INTO okwhip_mail_https_dispatch(dispatch_key,message_id,state,provider_id,created_at,updated_at)
 SELECT 'campaign:101:'||i,'fixture','accepted','r'||i,?,? FROM generate_series(1,50) i`, now, now)
	exec(`INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,sent_at,evidence,actor)
 VALUES('w1','test@example.invalid','example.invalid',?,?,?,'accepted',?,'{}',1)`, ws, now, now, now)
	find := func(line, box string) Row {
		t.Helper()
		summary, e := Inspect(ctx, db, 1, struct{}{})
		if e != nil {
			t.Fatal(e)
		}
		if len(summary.Recent) != 20 || summary.Recent[0].Reference == "" {
			t.Fatal("missing admin receipts")
		}
		raw, _ := json.Marshal(summary.Report)
		if strings.Contains(string(raw), "buyer") || strings.Contains(string(raw), "fixtureOnly") || strings.Contains(string(raw), "credential") {
			t.Fatal("private data in report")
		}
		for _, r := range summary.Rows {
			if r.Line == line && r.Mailbox == box {
				return r
			}
		}
		t.Fatal("row not found")
		return Row{}
	}
	resumeInput := func(line, box, reason string) ResumeInput {
		t.Helper()
		return ResumeInput{line, box, reason, find(line, box).PauseVersion}
	}
	record := func(line, ref, kind, note string) {
		t.Helper()
		if _, e := Record(ctx, db, 1, Event{line, ref, kind, note}); e != nil {
			t.Fatal(e)
		}
	}
	check := func(line, box string, paused bool) {
		t.Helper()
		err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
			if line == Resend {
				return CheckResend(ctx, tx, box)
			}
			return CheckOutreach(ctx, tx, box)
		})
		if paused && !errors.Is(err, ErrHeld) || !paused && err != nil {
			t.Fatalf("incorrect hold %s %s %v: %v", line, box, paused, err)
		}
	}
	if _, e := Record(ctx, db, 1, Event{Line: Resend, Reference: "other", Kind: "complaint"}); e == nil {
		t.Fatal("unmatched callback")
	}
	record(Resend, "r1", "hard_bounce", "")
	record(Resend, "r1", "hard_bounce", "")
	check(Resend, sender, false)
	if r := find(Resend, sender); r.Bounce7d != 1 || r.SentToday != 50 {
		t.Fatal(r)
	}
	record(Resend, "r2", "hard_bounce", "")
	check(Resend, sender, true)
	check(Resend, "other@example.invalid", false)
	check(Outreach, ws, false)
	if _, e := Resume(ctx, db, 1, resumeInput(Resend, sender, bouncePause)); e != nil {
		t.Fatal(e)
	}
	check(Resend, sender, false)
	if !suppression.IsSuppressed(suppression.Check(ctx, db, "buyer1@example.invalid")) {
		t.Fatal("recovery cleared suppression")
	}
	exec(`INSERT INTO okwhip_bulk_mail_consent_events VALUES('buyer3@example.invalid','granted','recipient_reply','fixture',1,1,1)`)
	record(Resend, "r3", "unsubscribe", "")
	exec(`DELETE FROM okwhip_suppressions WHERE value='buyer3@example.invalid'`)
	latest, e := db.GetValue(ctx, `SELECT state FROM okwhip_bulk_mail_consent_events WHERE email='buyer3@example.invalid' ORDER BY occurred_at DESC LIMIT 1`)
	if e != nil || latest.String() != "revoked" {
		t.Fatal("suppression removal revived old permission")
	}
	check(Resend, sender, false)
	exec(`INSERT INTO okwhip_unsubscribe_tokens(id,token_hash,recipient,group_id,task_id,item_id,provenance,issued_at,expires_at,created_at,updated_at)
 VALUES(1,'synthetic','Buyer4@EXAMPLE.INVALID',1,101,4,'campaign',1,2,1,1)`)
	exec(`INSERT INTO okwhip_unsubscribe_audit(suppression_id,actor,source,token_id,task_id,item_id,created_at,updated_at)
 VALUES(100,'public','u2_token',1,101,4,?,?)`, now, now)
	check(Resend, sender, true)
	if r := find(Resend, ""); r.Paused != optOutPause || r.Unsubscribe7d != 2 {
		t.Fatal(r)
	}
	if _, e := Resume(ctx, db, 1, resumeInput(Resend, "", optOutPause)); e != nil {
		t.Fatal(e)
	}
	check(Resend, sender, false)
	record(Outreach, "w1", "reply", "Stop SPAM and abuse")
	check(Outreach, ws, true)
	check(Resend, sender, false)
	if r := find(Outreach, ""); r.Paused != complaintPause || r.Replies7d != 1 || r.DailyLimit != 10 {
		t.Fatal(r)
	}
	if !suppression.IsSuppressed(suppression.Check(ctx, db, "test@example.invalid")) {
		t.Fatal("complaint did not suppress")
	}
	if _, e := Resume(ctx, db, 1, resumeInput(Outreach, "", complaintPause)); e != nil {
		t.Fatal(e)
	}
	record(Outreach, "w1", "complaint", "")
	check(Outreach, ws, false)
	record(Resend, "r5", "complaint", "")
	check(Resend, sender, true)
	stale := resumeInput(Resend, "", complaintPause)
	if _, e := Resume(ctx, db, 1, stale); e != nil {
		t.Fatal(e)
	}
	record(Resend, "r6", "complaint", "")
	if _, e := Resume(ctx, db, 1, stale); !errors.Is(e, ErrInvalid) {
		t.Fatal("stale admin action resumed a later complaint")
	}
	public, e := Summary(ctx, db)
	raw, _ := json.Marshal(public)
	if e != nil || strings.Contains(string(raw), "pause_version") {
		t.Fatal("MCP exposed acknowledgement version")
	}
	check(Resend, sender, true)
	exec(`INSERT INTO okwhip_mail_feedback(line,reference,kind,mailbox,stamp,actor) VALUES('outreach','auth','auth_failed',?,?,0)`, ws, now)
	if _, e := Resume(ctx, db, 1, ResumeInput{Outreach, ws, authPause, "1.0"}); e == nil {
		t.Fatal("auth failure bypass")
	}
	input.Email = ws
	input.Password = ""
	if _, e := Save(ctx, db, 1, input); e == nil {
		t.Fatal("empty credential after auth failure")
	}
	input.Password = "newPassword12345"
	if _, e := Save(ctx, db, 1, input); e != nil {
		t.Fatal(e)
	}
	check(Outreach, ws, false)
	exec(`INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,evidence,actor)
 VALUES('bad','missing@example.invalid','example.invalid',?,?,?,'rejected','{}',1)`, ws, now, now)
	exec(`INSERT INTO okwhip_mail_feedback(line,reference,kind,mailbox,stamp,actor) VALUES('outreach','bad','hard_bounce',?,?,0)`, ws, now)
	if r := find(Outreach, ws); r.SentToday != 1 || r.Sent7d != 2 || r.Paused != bouncePause {
		t.Fatal(r)
	}
	// A legitimate U3-only installation need not have enabled U2 yet.
	t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", "false")
	exec("ALTER TABLE okwhip_unsubscribe_tokens RENAME TO test_tokens")
	if _, e := Summary(ctx, db); e == nil {
		t.Fatal("partial U2 schema accepted")
	}
	exec("ALTER TABLE okwhip_unsubscribe_audit RENAME TO test_audit")
	if _, e := Summary(ctx, db); e != nil {
		t.Fatal(e)
	}
	if _, e := Resume(ctx, db, 1, resumeInput(Resend, "", complaintPause)); e != nil {
		t.Fatal(e)
	}
	// A verified callback for unrelated team mail is acknowledged once,
	// with no guessed address. A user cannot manufacture pending events.
	foreign := Event{Line: Resend, Reference: "transactional", Kind: "complaint"}
	for i := 0; i < 2; i++ {
		if _, e := Record(ctx, db, 0, foreign); e != nil {
			t.Fatal(e)
		}
	}
	exec(`INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,evidence,actor)
 VALUES('stuck','stale@example.invalid','example.invalid',?,?,?,'sending','{}',1),
 ('current','fresh@example.invalid','example.invalid',?,?,?,'sending','{}',1)`, ws, now-601, now, ws, now, now)
	pending := func(want int) {
		t.Helper()
		status, e := Inspect(ctx, db, 1, struct{}{})
		if e != nil || len(status.Pending) != want || status.Pending[0].Reference != "stuck" {
			t.Fatalf("pending reviews: %v %v", status.Pending, e)
		}
		if want > 1 && (status.Pending[1].Mailbox != "" || status.Pending[1].Recipient != "") {
			t.Fatal("unmatched event exposed unverified identities")
		}
	}
	pending(2)
	check(Resend, sender, false)
	record(Resend, "transactional", "reviewed_complaint", "")
	if _, e := Record(ctx, db, 0, foreign); e != nil {
		t.Fatal(e)
	}
	if _, e := Record(ctx, db, 1, Event{Line: Resend, Reference: "transactional", Kind: "reviewed_complaint"}); !errors.Is(e, ErrInvalid) {
		t.Fatal("repeated review accepted")
	}
	pending(1)
	// A callback arriving ahead of a provider acknowledgement must not
	// disappear. Defer admission until the suppression has committed.
	if _, e := Record(ctx, db, 0, Event{Line: Resend, Reference: "early", Kind: "complaint"}); e != nil {
		t.Fatal(e)
	}
	exec(`UPDATE okwhip_mail_https_dispatch SET provider_id='early' WHERE provider_id='r40'`)
	check(Resend, sender, true)
	check(Outreach, "second@okwhiptrade.com", true)
	for i := 0; i < 2; i++ {
		if e := MatchPending(ctx, db, "early"); e != nil {
			t.Fatal(e)
		}
	}
	pending(1)
	check(Resend, sender, true)
	check(Outreach, "second@okwhiptrade.com", false)
	if !suppression.IsSuppressed(suppression.Check(ctx, db, "buyer40@example.invalid")) {
		t.Fatal("early complaint did not reach global suppressions")
	}
	// Even a manual dismissal as unrelated must not hide a late match.
	exec(`UPDATE okwhip_mail_https_dispatch SET provider_id='transactional' WHERE provider_id='r41'`)
	pending(2)
	record(Resend, "transactional", "reviewed_complaint", "")
	pending(1)
	if !suppression.IsSuppressed(suppression.Check(ctx, db, "buyer41@example.invalid")) {
		t.Fatal("review did not apply newly matched complaint")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", "true")
	if _, e := Summary(ctx, db); e == nil {
		t.Fatal("enabled U2 without tables accepted")
	}
}
