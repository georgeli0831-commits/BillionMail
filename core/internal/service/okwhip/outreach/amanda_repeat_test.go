package outreach

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"github.com/google/uuid"
)

func TestAmandaRepeatCheckpoint(t *testing.T) {
	recipient := "Buyer@trade.invalid"
	emails := []string{recipient}
	draft := AmandaBatchText{Recipients: emails, Copies: []AmandaPersonalized{}, Subject: "Subject", Body: "Message"}
	b := batchContent{Draft: draft, Attempted: slices.Clone(emails)}
	old := AmandaReceipt{Recipient: recipient, Reference: "old", State: "accepted", SentAt: 1}
	receipts := []AmandaReceipt{old}
	// Older drafts recorded an attempted address without a reference.
	if b.reconcileForTest(receipts) || len(b.Attempted) > 0 {
		t.Fatal("legacy success stayed blocked")
	}
	mark := AmandaBatchDraftInput{Action: "mark", Recipient: recipient}
	if b.change(mark, emails, receipts) != nil {
		t.Fatal("first repeat refused")
	}
	if !b.reconcileForTest(receipts) || b.change(mark, emails, receipts) == nil {
		t.Fatal("an earlier acceptance cleared a new submission")
	}
	for _, state := range []string{"unknown", "sending", "rejected"} {
		later := AmandaReceipt{Recipient: recipient, Reference: "later", State: state}
		if !b.reconcileForTest(append(receipts, later)) {
			t.Fatal("unconfirmed repeat reopened", state)
		}
	}
	latest := old
	latest.Reference = "latest"
	receipts = append(receipts, latest)
	if b.reconcileForTest(receipts) || len(b.Attempted) != 0 || b.change(mark, emails, receipts) != nil {
		t.Fatal("new acceptance did not resolve repeat")
	}
}

func (b *batchContent) reconcileForTest(receipts []AmandaReceipt) bool {
	blocked, _ := b.reconcile(receipts)
	return blocked[b.Draft.Recipients[0]]
}

func TestAmandaRepeatPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	ctx := context.Background()
	const actor int64 = 7
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	limit := 50
	if _, err := SetAmandaLimit(ctx, db, actor, AmandaLimitChange{DailyLimit: &limit, Confirmed: true}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2030, 1, 7, 12, 0, 0, 0, time.UTC)
	var sent []outreachsmtp.Message
	s := amandaService{now: func() time.Time { return now }, send: func(_ context.Context, m outreachsmtp.Message) error {
		sent = append(sent, m)
		return nil
	}}
	d := personalizedDraft()
	key := strings.ToLower(d.Recipients[0])
	save := func() bulkmail.Review {
		t.Helper()
		review, err := bulkmail.SubmitManualReview(ctx, db, actor, bulkmail.ManualReviewInput{Addresses: strings.Join(d.Recipients, "\n") + "\n" + key, IdempotencyKey: uuid.NewString()})
		if err != nil || len(review.Snapshot.Rows) != 2 {
			t.Fatalf("new list deduplication: %v", err)
		}
		d.ReviewID = review.ID
		return review
	}
	preview := func() AmandaPreview {
		t.Helper()
		p, err := s.preview(ctx, db, actor, d)
		if err != nil || !p.Enabled || len(p.LastSentAt) != 2 {
			t.Fatalf("preview failed %v, %s", err, p.BlockReason)
		}
		return p
	}
	dispatch := func(p AmandaPreview, index int, ok bool) {
		t.Helper()
		before := len(sent)
		r, err := s.dispatch(ctx, db, actor, AmandaConfirm{AmandaDraft: d, Fingerprint: p.Fingerprint, Confirmed: true, Index: &index})
		if ok {
			if err != nil || r.State != "accepted" || len(sent) != before+1 || sent[before].To != d.Recipients[index] || sent[before].Body != d.Personalized[index].Body {
				t.Fatalf("repeat changed delivery %d: %v", index, err)
			}
		} else if err == nil || len(sent) != before {
			t.Fatal("stale dispatch accepted")
		}
	}
	save()
	first := preview()
	if !slices.Equal(first.LastSentAt, []int64{0, 0}) {
		t.Fatal("invented a prior delivery")
	}
	dispatch(first, 0, true)
	now = now.Add(time.Minute)
	dispatch(first, 1, true)
	second := preview()
	if !slices.Equal(second.LastSentAt, []int64{now.Unix() - 60, now.Unix()}) || len(second.Receipts) != 2 || second.Receipts[0].SentAt != now.Unix()-60 || second.Fingerprint == first.Fingerprint {
		t.Fatal("missing reviewed history")
	}
	dispatch(first, 0, false)
	d.Subject += " edited"
	stale := preview()
	d.Subject = first.Subject
	now = now.Add(time.Minute)
	dispatch(second, 0, true)
	now = now.Add(time.Minute)
	dispatch(second, 1, true)
	// Simulate legacy same-second receipts to retain the proof test, even
	// though the new dispatcher cannot create such timestamps.
	for i, r := range sent[2:] {
		exec("UPDATE okwhip_outreach_deliveries SET sent_at=? WHERE reference=?", second.LastSentAt[i], r.Reference)
	}
	now = now.Add(-2 * time.Minute)
	dispatch(second, 1, false)
	d.Subject = stale.Subject
	dispatch(stale, 0, false)
	// No clock advance. The same subject must still get a distinct proof.
	d.Subject = first.Subject
	if preview().Fingerprint == second.Fingerprint {
		t.Fatal("same-second acceptance invisible")
	}
	if sent[0].Reference == sent[2].Reference || sent[0].UnsubscribeURL == sent[2].UnsubscribeURL {
		t.Fatal("receipt or unsubscribe token reused")
	}
	review := save()
	if !bulkmail.AmandaReviewRecipient(review.Snapshot.Rows[0]) || review.Snapshot.Rows[0].Status != bulkmail.StatusAlreadySent {
		t.Fatal("reimported success unavailable")
	}
	get := AmandaBatchDraftInput{Action: "get", ReviewIDs: []int64{d.ReviewID}}
	batch, err := AmandaBatchDraft(ctx, db, actor, get)
	if err != nil || !slices.Equal(batch.Eligible, d.Recipients) || !slices.Equal(batch.LastSentAt, second.LastSentAt) {
		t.Fatalf("draft repeat history lost: %v", err)
	}
	zero := int64(0)
	text := AmandaBatchText{Recipients: d.Recipients, Subject: d.Subject, Body: d.Body, Individual: true, Copies: d.Personalized}
	if _, err := AmandaBatchDraft(ctx, db, actor, AmandaBatchDraftInput{Action: "save", Version: &zero, ReviewIDs: get.ReviewIDs, Draft: &text}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(3 * time.Minute)
	third := preview()
	dispatch(third, 0, true)
	now = now.Add(time.Minute)
	dispatch(third, 1, true)
	old, err := AmandaBatchDraft(ctx, db, actor, AmandaBatchDraftInput{Action: "get", ReviewIDs: []int64{first.ReviewID}})
	if err != nil || !slices.Equal(old.LastSentAt, []int64{now.Unix() - 60, now.Unix()}) {
		t.Fatal("old list omitted newer deliveries", err)
	}
	// An old acceptance cannot mask a different unresolved attempt.
	exec("INSERT INTO api_mail_logs VALUES (?,1,0)", key)
	blocked, err := bulkmail.PreviewManual(ctx, db, key)
	if err != nil || blocked.Rows[0].Reason != "pending_or_unknown_send" || blocked.Rows[0].LastSentAt != now.Unix()-60 || bulkmail.AmandaReviewRecipient(blocked.Rows[0]) {
		t.Fatal("new unresolved attempt masked", err)
	}
	if _, err = s.preview(ctx, db, actor, d); err == nil {
		t.Fatal("uncertain attempt after review")
	}
	old, err = AmandaBatchDraft(ctx, db, actor, get)
	if err != nil || !slices.Equal(old.Pending, d.Recipients[:1]) || old.Draft == nil || !slices.Equal(old.Draft.Recipients, d.Recipients) {
		t.Fatal("pending history erased draft edits", err)
	}
	exec("DELETE FROM api_mail_logs")
	for _, kind := range []string{"soft_bounce", "policy_rejection"} {
		exec("INSERT INTO okwhip_mail_feedback(line,reference,kind,mailbox,stamp,actor) VALUES('outreach',?,?,?,?,7)", sent[0].Reference, kind, outreachsmtp.AmandaEmail, now.Unix())
		preview()
		exec("INSERT INTO okwhip_mail_feedback(line,reference,kind,mailbox,stamp,actor) VALUES('outreach',?,?,?,?,7)", sent[4].Reference, kind, outreachsmtp.AmandaEmail, now.Unix())
		if _, err = s.preview(ctx, db, actor, d); err == nil {
			t.Fatal("latest failure treated as a successful repeat", kind)
		}
		exec("DELETE FROM okwhip_mail_feedback")
	}
	for _, kind := range []string{"complaint", "unsubscribe", "hard_bounce"} {
		exec("INSERT INTO okwhip_mail_feedback(line,reference,kind,mailbox,stamp,actor) VALUES('outreach',?,?,?,?,7)", sent[0].Reference, kind, outreachsmtp.AmandaEmail, now.Unix())
		if _, err = s.preview(ctx, db, actor, d); err == nil {
			t.Fatal("archived feedback ignored", kind)
		}
		exec("DELETE FROM okwhip_mail_feedback")
	}
	exec("INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES ('domain','east.invalid','test','test',1,1,'fixture')")
	if _, err = s.preview(ctx, db, actor, d); err == nil {
		t.Fatal("suppressed repeat")
	}
	count("okwhip_outreach_deliveries", 6)
}

func TestAmandaRepeatSchedulePostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	ctx := context.Background()
	const actor int64 = 7
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	limit := 10
	if _, err := SetAmandaLimit(ctx, db, actor, AmandaLimitChange{DailyLimit: &limit, Confirmed: true}); err != nil {
		t.Fatal(err)
	}
	exec("CREATE TABLE account (account_id bigint,status int)")
	exec("CREATE TABLE role (role_id bigint,status int,role_name text)")
	exec("CREATE TABLE account_role(account_id bigint,role_id bigint)")
	exec("INSERT INTO account VALUES (7,1)")
	exec("INSERT INTO role VALUES(1,1,'admin')")
	exec("INSERT INTO account_role VALUES(7,1)")
	now := time.Date(2030, 1, 7, 12, 0, 0, 0, time.UTC)
	var sent []outreachsmtp.Message
	s := amandaService{now: func() time.Time { return now }, send: func(_ context.Context, m outreachsmtp.Message) error { sent = append(sent, m); return nil }}
	s.wait = func(_ context.Context, d time.Duration) error { now = now.Add(d); return nil }
	// A finished managed campaign is historical. A queued recipient without
	// a matching confirmed delivery must stay blocked.
	exec("INSERT INTO okwhip_bulk_campaigns VALUES(101,20,7,1,'test','test',1,'{}')")
	exec("INSERT INTO okwhip_bulk_campaign_recipients(email,task_id,recipient_id) VALUES('buyer@east.invalid',20,1)")
	d := personalizedDraft()
	list, err := bulkmail.SubmitManualReview(ctx, db, actor, bulkmail.ManualReviewInput{Addresses: strings.Join(d.Recipients, "\n"), IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	d.ReviewID = list.ID
	d.SendAt = now.Add(5 * time.Minute).Unix()
	if _, err := s.preview(ctx, db, actor, d); err == nil {
		t.Fatal("orphan campaign recipient became eligible")
	}
	exec("INSERT INTO recipient_info VALUES (1,20,'Buyer@east.invalid',1,'')")
	exec("INSERT INTO okwhip_mail_https_dispatch(dispatch_key,message_id,state,provider_id,created_at,updated_at) VALUES ('campaign:20:1','synthetic','accepted','provider',11,12)")
	schedule := func(want []int64) int64 {
		t.Helper()
		p, err := s.preview(ctx, db, actor, d)
		if err != nil || !p.Enabled || !slices.Equal(p.LastSentAt, want) {
			t.Fatalf("scheduled history %v: %v", p.LastSentAt, err)
		}
		input := AmandaScheduleRequest{Action: "create", Draft: &d, Confirmed: true, Fingerprint: p.Fingerprint}
		result, err := s.schedule(ctx, db, actor, input)
		if err != nil || result.ID <= 0 {
			t.Fatalf("schedule refused: %v", err)
		}
		if retry, err := s.schedule(ctx, db, actor, input); err != nil || retry.ID != result.ID {
			t.Fatal("retry created another job", err)
		}
		return result.ID
	}
	schedule([]int64{12, 0})
	now = now.Add(5 * time.Minute)
	s.runScheduled(ctx, db, actor)
	first := now.Unix()
	d.SendAt = now.Add(5 * time.Minute).Unix()
	schedule([]int64{first - 60, first})
	now = now.Add(5 * time.Minute)
	s.runScheduled(ctx, db, actor)
	s.runScheduled(ctx, db, actor)
	if len(sent) != 4 || sent[0].Reference == sent[2].Reference || sent[2].Body != d.Personalized[0].Body || sent[3].Body != d.Personalized[1].Body {
		t.Fatal("scheduled repeat misdelivered")
	}
	count("okwhip_amanda_schedules WHERE state='completed' AND accepted=2", 2)
	// A later submission in another channel was not shown at confirmation.
	d.SendAt = now.Add(5 * time.Minute).Unix()
	schedule([]int64{now.Unix() - 60, now.Unix()})
	exec("INSERT INTO api_mail_logs VALUES ('chef@west.invalid',2,?)", now.Unix())
	now = now.Add(5 * time.Minute)
	s.runScheduled(ctx, db, actor)
	count("okwhip_amanda_schedules WHERE state='stopped' AND accepted=0", 1)
	if len(sent) != 4 {
		t.Fatal("intervening delivery did not invalidate the old schedule")
	}
}
