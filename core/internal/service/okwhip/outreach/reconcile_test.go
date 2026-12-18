package outreach

import (
	"context"
	"errors"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/mailhealth"
	"github.com/gogf/gf/v2/database/gdb"
)

func testReconcile(t *testing.T, db gdb.DB) {
	ctx := context.Background()
	now := time.Now().UTC().Unix()
	for _, item := range []struct {
		ref, state string
		age        int64
	}{
		{"old", "sending", 600}, {"unknown", "unknown", 720}, {"recent", "sending", 300},
		{"future", "unknown", -60}, {"settled", "accepted", 800}, {"denied", "rejected", 800},
		{"conflict", "unknown", 900},
	} {
		if _, err := db.Exec(ctx, `INSERT INTO okwhip_outreach_deliveries
 (reference,email,company_domain,mailbox,scheduled_at,next_at,state,evidence,actor)
 VALUES(?,'buyer@example.net','example.net','alex@okwhiptrade.com',?,?,?,'{"step":2}',7)`,
			"test-"+item.ref, now-item.age, now-item.age+154, item.state); err != nil {
			t.Fatal(err)
		}
	}
	// Configuration, original author, rate windows, U2, opt-ins and suppression
	// must be unchanged by either decision. Keep credential material inside SQL.
	snapshot := func() string {
		t.Helper()
		value, err := db.GetValue(ctx, `SELECT md5(jsonb_build_array(
   (SELECT jsonb_agg(to_jsonb(m) ORDER BY email) FROM okwhip_outreach_mailboxes m),
   (SELECT jsonb_agg(to_jsonb(s) ORDER BY id) FROM okwhip_suppressions s),
   (SELECT jsonb_agg(to_jsonb(c) ORDER BY email,occurred_at,state) FROM okwhip_bulk_mail_consent_events c),
   (SELECT jsonb_agg(to_jsonb(u) ORDER BY id) FROM okwhip_unsubscribe_tokens u),
   (SELECT jsonb_agg(to_jsonb(f) ORDER BY id) FROM okwhip_mail_feedback f),
   (SELECT jsonb_agg(jsonb_build_array(id,reference,mailbox,scheduled_at,next_at,actor) ORDER BY id) FROM okwhip_outreach_deliveries)
 )::text)`)
		if err != nil || value.String() == "" {
			t.Fatal("could not snapshot protected fixture")
		}
		return value.String()
	}
	before := snapshot()
	valid := mailhealth.Event{Line: mailhealth.Outreach, Reference: "test-old", Kind: "verified_sent"}
	refuse := func(actor int64, e mailhealth.Event) {
		t.Helper()
		if ok, err := Reconcile(ctx, db, actor, e); ok || !errors.Is(err, mailhealth.ErrInvalid) {
			t.Fatalf("invalid decision was not refused, ok %v err %v", ok, err)
		}
	}
	refuse(0, valid)
	for _, ref := range []string{"", "test-%", "test-old ", "test-recent", "test-future", "test-settled", "test-denied", "test-missing"} {
		e := valid
		e.Reference = ref
		refuse(11, e)
	}
	e := valid
	e.Line = mailhealth.Resend
	refuse(11, e)
	e = valid
	e.Note = "must never be stored"
	refuse(11, e)
	e = valid
	e.Kind = "reply"
	refuse(11, e)
	for _, target := range []struct{ ref, kind, prior, next string }{
		{"test-old", "verified_sent", "sending", "accepted"},
		{"test-unknown", "verified_unsent", "unknown", "rejected"},
	} {
		e = valid
		e.Reference = target.ref
		e.Kind = target.kind
		if ok, err := Reconcile(ctx, db, 11, e); err != nil || !ok {
			t.Fatalf("manual verification failed %v", err)
		}
		refuse(12, e)
		row, err := db.GetOne(ctx, `SELECT state,sent_at,scheduled_at,evidence->>'step' AS step,
  evidence->'reconciliation'->>'actor' AS checked_by,evidence->'reconciliation'->>'stamp' AS checked_at,
  evidence->'reconciliation'->>'kind' AS decision,evidence->'reconciliation'->>'previous_state' AS prior
  FROM okwhip_outreach_deliveries WHERE reference=?`, target.ref)
		if err != nil || row.IsEmpty() {
			t.Fatal("receipt not found")
		}
		expected := int64(0)
		if target.next == "accepted" {
			expected = row["scheduled_at"].Int64()
		}
		if row["sent_at"].Int64() != expected || row["state"].String() != target.next ||
			row["step"].Int() != 2 || row["checked_by"].Int64() != 11 || row["checked_at"].Int64() < now ||
			row["decision"].String() != target.kind || row["prior"].String() != target.prior {
			t.Fatal("incorrect decision, timestamp or audit evidence")
		}
	}
	results := make(chan bool, 2)
	for i, kind := range []string{"verified_sent", "verified_unsent"} {
		go func(actor int64, kind string) {
			ok, err := Reconcile(ctx, db, actor, mailhealth.Event{Line: "outreach", Reference: "test-conflict", Kind: kind})
			if ok && err != nil || !ok && !errors.Is(err, mailhealth.ErrInvalid) {
				t.Error("unexpected concurrent decision error")
			}
			results <- ok
		}(int64(i+11), kind)
	}
	if a, b := <-results, <-results; a == b {
		t.Fatal("exactly one conflicting manual decision must succeed")
	}
	if before != snapshot() {
		t.Fatal("manual review altered other protected data or sent again")
	}
}
