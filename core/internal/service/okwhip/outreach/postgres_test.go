package outreach

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/mailhealth"
	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/internal/service/okwhip/outreachpolicy"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

// Run only against a new disposable local fixture. SMTP is replaced by a
// recording sink. A preview must not reserve a row, sign a link or dial.
func TestOutreachPostgres(t *testing.T) {
	if os.Getenv("OKWHIP_OUTREACH_TEST_POSTGRES") != "true" {
		t.Skip("isolated PostgreSQL fixture required")
	}
	ctx := context.Background()
	schema := "outreach_test_" + strconv.FormatInt(time.Now().UnixNano(), 10)
	port := os.Getenv("OKWHIP_OUTREACH_TEST_PORT")
	if port == "" {
		port = "25637"
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n < 1024 {
		t.Fatal("invalid fixture port")
	}
	db, err := gdb.New(gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: port, User: "outreach_fixture",
		Pass: "synthetic-outreach-fixture-only", Name: "outreach_fixture", Namespace: schema})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(ctx) })
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(table string, want int) {
		t.Helper()
		n, err := db.GetCount(ctx, "SELECT count(*) FROM "+table)
		if err != nil || n != want {
			t.Fatalf("table %s expected %d got %d (%v)", table, want, n, err)
		}
	}
	exec("CREATE SCHEMA " + schema)
	t.Cleanup(func() { exec("DROP SCHEMA " + schema + " CASCADE") })
	exec("CREATE TABLE bm_contact_groups (id SERIAL PRIMARY KEY,name TEXT UNIQUE NOT NULL)")
	for _, list := range [][]string{suppression.SchemaStatements(), unsubscribe.SchemaStatements(), bulkmail.ConsentSchemaStatements(),
		bulkmail.CampaignSchemaStatements(), mailprovider.SchemaStatements(), mailhealth.SchemaStatements()} {
		for _, q := range list {
			exec(q)
		}
	}
	in := synthetic(t)
	for _, key := range []string{"BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED",
		"BILLIONMAIL_OKWHIP_U2_ENABLED", "BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED"} {
		t.Setenv(key, "true")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_OUTREACH_BROKER_TOKEN_FILE", "/nonexistent/fixture")
	t.Setenv(unsubscribe.PublicOriginEnv, "https://console.okwhipwholesale.com")
	t.Setenv("OKWHIP_AB_TEST_RECIPIENTS", "")
	t.Setenv(companyEnv, "Synthetic Kitchen LLC")
	t.Setenv(outreachsmtp.EnabledEnv, "false")
	now := time.Date(2030, 1, 7, 15, 0, 0, 0, time.UTC)
	var calls atomic.Int32
	var providerError error
	s := service{now: func() time.Time { return now },
		settings: func() (mailprovider.SettingsView, error) {
			return mailprovider.SettingsView{PostalAddress: "1 Test Drive, Test City, NY 10000"}, nil
		},
		send: func(_ context.Context, msg outreachsmtp.Message) error {
			calls.Add(1)
			if !strings.HasPrefix(msg.UnsubscribeURL, "https://console.okwhipwholesale.com/api/okwhip/unsubscribe?token=") || msg.Company != "Synthetic Kitchen LLC" || msg.Credential == "" {
				t.Error("missing private link, company or credentials")
			}
			return providerError
		}}
	preview := func(in Input, expected error) Receipt {
		t.Helper()
		r, e := s.run(ctx, db, 7, in, false)
		if !errors.Is(e, expected) {
			t.Fatalf("preview error=%v, expected %v", e, expected)
		}
		return r
	}
	confirm := func(in Input, r Receipt) Input {
		in.Fingerprint = r.Fingerprint
		in.Confirmed = true
		return in
	}
	grant := func(email string) {
		t.Helper()
		_, err := bulkmail.RecordConsent(ctx, db, 7, bulkmail.ConsentInput{Email: email, Source: "confirmed_form", Reference: "synthetic opt-in", OccurredAt: time.Now().Add(-time.Minute).Unix(), Explicit: true})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"alex", "sam"} {
		if _, err := mailhealth.Save(ctx, db, 7, mailhealth.Mailbox{Email: id + "@okwhiptrade.com", Name: "Sample Person", Limits: []int{1, 2, 3, 4, 5}, Active: true, Password: "abcd efgh ijkl mnop"}); err != nil {
			t.Fatal(err)
		}
	}
	exec("UPDATE okwhip_outreach_mailboxes SET activated=?", now.Unix())
	preview(in, ErrPermission)
	grant(in.Candidate.Email)
	r := preview(in, nil)
	if r.Step != 1 || r.DailyLimit != 1 || r.Mailbox != "alex@okwhiptrade.com" || r.State != "preview" {
		t.Fatal("first preview mismatch")
	}
	count("okwhip_unsubscribe_tokens", 0)
	count("okwhip_outreach_deliveries", 0)
	confirmed := confirm(in, r)
	if _, e := s.run(ctx, db, 7, confirmed, true); e != outreachsmtp.ErrDisabled {
		t.Fatal("disabled send admitted")
	}
	t.Setenv(outreachsmtp.EnabledEnv, "true")
	changed := confirmed
	changed.Body += " Changed."
	if _, e := s.run(ctx, db, 7, changed, true); e != ErrPreview {
		t.Fatal("modified message accepted")
	}
	exec("INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES('domain','example.com','test','manual',1,1,'fixture')")
	if _, e := s.run(ctx, db, 7, confirmed, true); PublicError(e) != "该地址或域名已禁止联系" {
		t.Fatal("late suffix suppression ignored")
	}
	exec("DELETE FROM okwhip_suppressions WHERE value='example.com'")
	// A failed U2 issue must roll back the reservation and never hit the sink.
	exec("ALTER TABLE okwhip_unsubscribe_tokens ADD CONSTRAINT reject_fixture CHECK (provenance <> 'outreach')")
	if _, e := s.run(ctx, db, 7, confirmed, true); e != ErrUnavailable || calls.Load() != 0 {
		t.Fatal("failed U2 issuance did not prevent delivery")
	}
	exec("ALTER TABLE okwhip_unsubscribe_tokens DROP CONSTRAINT reject_fixture")
	count("okwhip_unsubscribe_tokens", 0)
	count("okwhip_outreach_deliveries", 0)
	type result struct {
		r   Receipt
		err error
	}
	out := make(chan result, 2)
	for range 2 {
		go func() { r, err := s.run(ctx, db, 7, confirmed, true); out <- result{r, err} }()
	}
	first, other := <-out, <-out
	if first.err != nil {
		first, other = other, first
	}
	if first.err != nil || first.r.State != "accepted" || other.err == nil || calls.Load() != 1 || r.Reference == "" || first.r.Reference != r.Reference {
		t.Fatalf("concurrent dispatch mismatch %v %v %d", first.err, other.err, calls.Load())
	}
	count("okwhip_outreach_deliveries", 1)
	count("okwhip_unsubscribe_tokens", 1)
	count(`okwhip_unsubscribe_tokens t JOIN okwhip_outreach_deliveries d ON t.task_id=d.id AND t.item_id=d.id AND t.recipient=d.email
 JOIN bm_contact_groups g ON g.id=t.group_id WHERE t.provenance='outreach' AND g.name='OK Whip Workspace opt-outs'
 AND d.next_at-d.scheduled_at BETWEEN 120 AND 240 AND d.state='accepted'`, 1)
	next := in
	next.Candidate.Email = "other@east.example.com"
	grant(next.Candidate.Email)
	preview(next, outreachpolicy.ErrDomain)
	next.Candidate.Email = "other@example.org"
	grant(next.Candidate.Email)
	preview(next, ErrTiming)
	now = now.Add(241 * time.Second)
	r = preview(next, nil)
	if r.Mailbox != "sam@okwhiptrade.com" {
		t.Fatal("sender rotation failed")
	}
	// Once reserved, a closed browser must not interrupt SMTP.
	browser, disconnect := context.WithCancel(ctx)
	defer disconnect()
	sink := s.send
	s.send = func(delivery context.Context, msg outreachsmtp.Message) error {
		disconnect()
		deadline, ok := delivery.Deadline()
		if !ok || delivery.Err() != nil || time.Until(deadline) > 40*time.Second || time.Until(deadline) < 35*time.Second {
			t.Error("committed attempt did not own a bounded independent deadline")
		}
		return sink(delivery, msg)
	}
	second, e := s.run(browser, db, 7, confirm(next, r), true)
	s.send = sink
	if e != nil || second.State != "accepted" {
		t.Fatalf("second submission failed %v", e)
	}
	now = now.Add(241 * time.Second)
	another := in
	another.Candidate.Email = "buyer@example.net"
	grant(another.Candidate.Email)
	preview(another, ErrQuota)
	preview(in, ErrTiming)
	now = now.Add(72 * time.Hour)
	if preview(in, nil).Step != 2 {
		t.Fatal("third business day not released")
	}
	if _, err := mailhealth.Record(ctx, db, 7, mailhealth.Event{Line: "outreach", Kind: "reply", Reference: first.r.Reference}); err != nil {
		t.Fatal(err)
	}
	preview(in, ErrStopped)
	providerError = outreachsmtp.ErrUnknown
	pending, e := s.run(ctx, db, 7, confirm(next, preview(next, nil)), true)
	if e != outreachsmtp.ErrUnknown || pending.State != "unknown" {
		t.Fatal("ambiguous acceptance not held")
	}
	now = now.Add(241 * time.Second)
	preview(next, ErrStopped)
	providerError = outreachsmtp.ErrAuth
	failed, e := s.run(ctx, db, 7, confirm(another, preview(another, nil)), true)
	if e != outreachsmtp.ErrAuth || failed.State != "rejected" {
		t.Fatal("authentication failure mishandled")
	}
	count("okwhip_outreach_mailboxes WHERE NOT active", 1)
	count("okwhip_outreach_deliveries WHERE state='unknown'", 1)
	count("okwhip_outreach_deliveries WHERE state='rejected'", 1)
	count("okwhip_outreach_deliveries WHERE state='sending'", 0)
	count("okwhip_mail_feedback WHERE line='outreach' AND kind='auth_failed' AND actor=0", 1)
	count("okwhip_suppressions", 0)
	now = now.Add(24 * time.Hour)
	providerError = outreachsmtp.ErrRejected
	if _, e = s.run(ctx, db, 7, confirm(another, preview(another, nil)), true); e != outreachsmtp.ErrRejected {
		t.Fatal("generic SMTP rejection misclassified")
	}
	count("okwhip_suppressions", 0)
	now = now.Add(241 * time.Second)
	providerError = outreachsmtp.ErrHardBounce
	bounced, e := s.run(ctx, db, 7, confirm(another, preview(another, nil)), true)
	if e != outreachsmtp.ErrHardBounce || bounced.State != "rejected" {
		t.Fatal("permanent destination error mishandled")
	}
	count("okwhip_mail_feedback WHERE line='outreach' AND kind='hard_bounce' AND actor=0", 1)
	count("okwhip_suppressions WHERE kind='email' AND source='mail_hard_bounce'", 1)
	count("okwhip_outreach_deliveries WHERE state='accepted'", 2)
	if !suppression.IsSuppressed(suppression.Check(ctx, db, another.Candidate.Email)) {
		t.Fatal("permanent bounce missing global suppression")
	}
	preview(another, outreachpolicy.ErrSuppressed)
	t.Run("Reconcile", func(t *testing.T) {
		before := calls.Load()
		testReconcile(t, db)
		if calls.Load() != before {
			t.Fatal("reconciliation triggered SMTP")
		}
	})
}
