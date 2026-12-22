package outreach

import (
	"context"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"github.com/google/uuid"
)

func TestAmandaReviewedReschedulePostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	ctx := context.Background()
	const actor int64 = 7
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	exec("CREATE TABLE account (account_id bigint,status int)")
	exec("CREATE TABLE role (role_id bigint,status int,role_name text)")
	exec("CREATE TABLE account_role(account_id bigint,role_id bigint)")
	exec("INSERT INTO account VALUES (7,1)")
	exec("INSERT INTO role VALUES(1,1,'admin')")
	exec("INSERT INTO account_role VALUES(7,1)")
	now := time.Date(2030, 1, 7, 12, 0, 0, 0, time.UTC)
	var calls []outreachsmtp.Message
	s := amandaService{
		now:  func() time.Time { return now },
		wait: func(_ context.Context, delay time.Duration) error { now = now.Add(delay); return nil },
		send: func(_ context.Context, m outreachsmtp.Message) error { calls = append(calls, m); return nil },
	}
	d := personalizedDraft()
	newList := func() int64 {
		t.Helper()
		r, err := bulkmail.SubmitManualReview(ctx, db, actor, bulkmail.ManualReviewInput{
			Addresses: strings.Join(d.Recipients, "\n"), IdempotencyKey: uuid.NewString(),
		})
		if err != nil {
			t.Fatal(err)
		}
		return r.ID
	}
	preview := func() AmandaPreview {
		t.Helper()
		p, err := s.preview(ctx, db, actor, d)
		if err != nil || !p.Enabled {
			t.Fatal("unexpected block", err, p.BlockReason)
		}
		return p
	}
	reject := func(reason string) {
		t.Helper()
		if _, err := s.preview(ctx, db, actor, d); err != ErrSelection {
			t.Fatalf("%s: expected history block, got %v", reason, err)
		}
	}
	first := newList()
	d.ReviewID = first
	initial := preview()
	for i := range d.Recipients {
		if _, err := s.dispatch(ctx, db, actor, AmandaConfirm{AmandaDraft: d, Index: &i, Confirmed: true, Fingerprint: initial.Fingerprint}); err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Minute)
	}
	if len(calls) != 2 {
		t.Fatal("fixture setup")
	}
	d.SendAt = now.Add(time.Hour).Unix()
	retry := newList()
	d.ReviewID = retry
	before := preview()
	for i, reason := range []string{"ali_frequency", "ali_spam"} {
		exec("INSERT INTO okwhip_mail_feedback(line,reference,mailbox,actor,stamp,kind,reason) VALUES('outreach',?,?,7,?,'policy_rejection',?)", calls[i].Reference, outreachsmtp.AmandaEmail, now.Unix(), reason)
	}
	reject("hold still active")
	st, err := s.status(ctx, db, actor, AmandaLookup{})
	if err != nil || !st.BatchPaused {
		t.Fatal("expected pause", err)
	}
	if ok, err := SetAmandaLimit(ctx, db, actor, AmandaLimitChange{Confirmed: true, Resume: true, PauseVersion: st.PauseVersion}); !ok || err != nil {
		t.Fatal("release", err)
	}
	request := AmandaScheduleRequest{Action: "create", Draft: &d, Fingerprint: before.Fingerprint, Confirmed: true}
	if _, err = s.schedule(ctx, db, actor, request); err != ErrPreview {
		t.Fatal("pre-release approval reused", err)
	}
	d.ReviewID = first
	reject("original list has no matching receipt snapshot")
	d.ReviewID = retry
	d.SendAt = 0
	reject("immediate")
	d.SendAt = now.Add(time.Hour).Unix()
	d.Channel = directMail
	reject("other channel")
	d.Channel = ""
	ref := calls[0].Reference
	exec("UPDATE okwhip_amanda_pacing SET actor=8")
	reject("different owner acknowledged feedback")
	exec("UPDATE okwhip_amanda_pacing SET actor=7")
	for _, check := range []struct{ label, change, restore string }{
		{"wrong feedback author", "actor=8", "actor=7"},
		{"wrong feedback mailbox", "mailbox='other@fixture.invalid'", "mailbox='amanda@okwhiptrade.com'"},
		{"unclassified policy failure", "reason=''", "reason='ali_frequency'"},
		{"temporary failure", "kind='soft_bounce', reason='needs_review'", "kind='policy_rejection', reason='ali_frequency'"},
	} {
		exec("UPDATE okwhip_mail_feedback SET "+check.change+" WHERE reference=?", ref)
		reject(check.label)
		exec("UPDATE okwhip_mail_feedback SET "+check.restore+" WHERE reference=?", ref)
	}
	exec("UPDATE okwhip_outreach_deliveries SET evidence=evidence||'{\"channel\":\"directmail\"}'::jsonb WHERE reference=?", ref)
	reject("historical non-Amanda delivery")
	exec("UPDATE okwhip_outreach_deliveries SET evidence=evidence-'channel' WHERE reference=?", ref)
	exec("UPDATE okwhip_outreach_deliveries SET sent_at=sent_at+1 WHERE reference=?", ref)
	reject("changed receipt")
	exec("UPDATE okwhip_outreach_deliveries SET sent_at=sent_at-1 WHERE reference=?", ref)
	for _, kind := range []string{"unsubscribe", "complaint", "hard_bounce", "soft_bounce"} {
		exec("INSERT INTO okwhip_mail_feedback(line,reference,mailbox,actor,stamp,kind) VALUES('outreach',?,?,7,?,?)", ref, outreachsmtp.AmandaEmail, now.Unix(), kind)
		reject(kind)
		exec("DELETE FROM okwhip_mail_feedback WHERE reference=? AND kind=?", ref, kind)
	}
	p := preview()
	if len(p.LastSentAt) != 2 || p.LastSentAt[0] <= 0 || p.LastSentAt[1] <= 0 || p.Fingerprint == before.Fingerprint {
		t.Fatal("missing repeat history or release binding")
	}
	request.Fingerprint = p.Fingerprint
	if _, err = s.schedule(ctx, db, actor, request); err != nil {
		t.Fatal("newly reviewed schedule", err)
	}
	count("okwhip_amanda_schedules WHERE state='pending'", 1)
	count("okwhip_outreach_deliveries", 2)
	now = now.Add(time.Hour)
	s.runScheduled(ctx, db, actor)
	s.runScheduled(ctx, db, actor)
	count("okwhip_amanda_schedules WHERE state='completed' AND accepted=2", 1)
	count("okwhip_mail_feedback WHERE kind='policy_rejection'", 2)
	if len(calls) != 4 || calls[2].To != d.Recipients[0] || calls[3].To != d.Recipients[1] {
		t.Fatal("unexpected scheduled deliveries")
	}
}
