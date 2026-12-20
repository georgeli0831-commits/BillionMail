package outreach

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"github.com/google/uuid"
)

func TestAmandaBatchAndConversationPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	ctx := context.Background()
	const actor int64 = 7
	limit := 700
	if ok, err := SetAmandaLimit(ctx, db, actor, AmandaLimitChange{DailyLimit: &limit, Confirmed: true}); !ok || err != nil {
		t.Fatal(err)
	}
	now := time.Date(2030, 1, 7, 12, 0, 0, 0, time.UTC)
	var sent []outreachsmtp.Message
	s := amandaService{now: func() time.Time { return now }, send: func(_ context.Context, m outreachsmtp.Message) error { sent = append(sent, m); return nil }}
	var ids []int64
	var addresses []string
	for i := range 700 {
		addresses = append(addresses, fmt.Sprintf("Buyer%03d@sub.vendor.invalid", i))
	}
	addresses[699] = "Last@sub.west.invalid"
	save := func(who int64, group []string) int64 {
		r, err := bulkmail.SubmitManualReview(ctx, db, who, bulkmail.ManualReviewInput{Addresses: strings.Join(group, "\n"), IdempotencyKey: uuid.NewString()})
		if err != nil || r.Snapshot.Rows[0].Reason != "missing_email_opt_in" {
			t.Fatalf("manual preview should not fabricate consent: %v", err)
		}
		return r.ID
	}
	for i := 0; i < 700; i += 50 {
		ids = append(ids, save(actor, addresses[i:i+50]))
	}
	d := AmandaDraft{ReviewID: ids[0], ReviewIDs: ids, Recipients: addresses, BatchReviewed: true, Subject: "Test order", Body: "A private test message."}
	other := save(actor+1, []string{"other@third.invalid"})
	for _, bad := range [][]int64{{ids[0], other}, {ids[0], ids[0]}, {ids[1], ids[0]}, {}, make([]int64, 21)} {
		if _, err := s.status(ctx, db, actor, AmandaLookup{ReviewID: ids[0], ReviewIDs: bad}); err == nil {
			t.Fatal("unsafe linked list")
		}
	}
	p, err := s.preview(ctx, db, actor, d)
	if err != nil || !p.Enabled || len(p.Recipients) != 700 || len(p.ReviewIDs) != 14 {
		t.Fatalf("700-row preview: %v %s", err, p.BlockReason)
	}
	count("okwhip_outreach_deliveries", 0)
	count("okwhip_bulk_mail_consent_events", 0)
	count("okwhip_bulk_campaigns", 0)
	zero, one := 0, 1
	c := AmandaConfirm{AmandaDraft: d, Fingerprint: p.Fingerprint, Confirmed: true, Index: &zero}
	exec("INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES('domain','west.invalid','test','test',1,1,'fixture')")
	if _, err := s.dispatch(ctx, db, actor, c); err == nil || len(sent) != 0 {
		t.Fatal("last group suppression not checked")
	}
	exec("DELETE FROM okwhip_suppressions WHERE value='west.invalid'")
	// Select across the first and last groups. Each event belongs to its
	// source review, while the signature covers the whole ordered selection.
	d.Recipients = []string{addresses[0], addresses[699]}
	p, err = s.preview(ctx, db, actor, d)
	if err != nil {
		t.Fatal(err)
	}
	c.AmandaDraft, c.Fingerprint = d, p.Fingerprint
	first, err := s.dispatch(ctx, db, actor, c)
	if err != nil || first.State != "accepted" || len(sent) != 1 {
		t.Fatalf("no grant dispatch: %v", err)
	}
	now = now.Add(15 * time.Minute)
	c.Index = &one
	second, err := s.dispatch(ctx, db, actor, c)
	if err != nil || second.State != "accepted" || len(sent) != 2 {
		t.Fatalf("continuation: %v", err)
	}
	last, err := s.status(ctx, db, actor, AmandaLookup{ReviewID: ids[13]})
	if err != nil || len(last.Receipts) != 1 || last.Receipts[0].Reference != second.Reference {
		t.Fatal("wrong receipt owner")
	}
	count("okwhip_outreach_deliveries WHERE evidence->>'batch_reviewed'='true' AND NOT jsonb_exists(evidence,'consent_at') AND NOT jsonb_exists(evidence,'requested')", 2)
	count("okwhip_bulk_mail_consent_events", 0)
	count("okwhip_amanda_messages WHERE content LIKE '%private%'", 0)

	now = now.Add(time.Minute)
	customer := strings.ToLower(addresses[0])
	incoming := outreachsmtp.AmandaInbound{Reference: first.Reference, Sender: customer, MessageID: "<item1@sub.vendor.invalid>", Subject: "Re: Test order", Body: "Can we discuss this order?", ReceivedAt: now.Unix()}
	reads := 0
	mock := func(_ context.Context, _ string, c outreachsmtp.AmandaCursor, lookup outreachsmtp.AmandaReceiptLookup) (outreachsmtp.AmandaScan, error) {
		reads++
		if addr, err := lookup(incoming.Reference); err != nil || addr != customer {
			t.Fatal("message linked by wrong sender")
		}
		forged := incoming
		forged.Sender = "other@other.invalid"
		return syntheticReplies(c, []outreachsmtp.AmandaInbound{forged, incoming}), nil
	}
	sync := func(n int) AmandaThread {
		list, err := s.conversations(ctx, db, actor, AmandaThreadsInput{Sync: true}, mock)
		if err != nil || list.Synced != n || len(list.Threads) != 1 {
			t.Fatalf("inbound sync result %d: %v", list.Synced, err)
		}
		return list.Threads[0]
	}
	if _, err := s.conversations(ctx, db, actor+1, AmandaThreadsInput{Sync: true}, mock); err == nil || reads != 0 {
		t.Fatal("unauthorized inbox access")
	}
	thread := sync(1)
	if thread.ID != first.Reference || len(thread.Messages) != 2 || thread.Messages[1].Body != incoming.Body || thread.Recipient != addresses[0] {
		t.Fatal("first reply lost or misrouted")
	}
	sync(0)
	next := AmandaReplyInput{ThreadID: first.Reference, Body: "Here is the requested information."}
	preview, _, err := s.reply(ctx, db, actor, next, "")
	if err != nil || preview.Subject != "Re: Test order" || preview.Recipient != addresses[0] {
		t.Fatalf("reply preview: %v", err)
	}
	changed := next
	changed.Body += "changed"
	if _, _, err = s.reply(ctx, db, actor, changed, preview.Fingerprint); err == nil {
		t.Fatal("tampered reply sent")
	}
	if _, _, err = s.reply(ctx, db, actor+1, next, preview.Fingerprint); err == nil {
		t.Fatal("other actor replied")
	}
	if _, _, err = s.reply(ctx, db, actor, AmandaReplyInput{ThreadID: second.Reference, Body: "Unrelated"}, ""); err == nil {
		t.Fatal("outbound alone cannot open a reply")
	}
	now = now.Add(time.Minute)
	_, answer, err := s.reply(ctx, db, actor, next, preview.Fingerprint)
	if err != nil || answer.State != "accepted" || len(sent) != 3 || sent[2].InReplyTo != incoming.MessageID || sent[2].To != addresses[0] {
		t.Fatalf("reply submit: %v", err)
	}
	if _, _, err = s.reply(ctx, db, actor, next, preview.Fingerprint); err == nil {
		t.Fatal("duplicate reply replayed")
	}
	stale, _, err := s.reply(ctx, db, actor, next, "")
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	incoming.Reference = answer.Reference
	incoming.ReceivedAt = now.Unix()
	incoming.MessageID = "<item2@sub.vendor.invalid>"
	incoming.Body = "What about the next order?"
	thread = sync(1)
	if len(thread.Messages) != 4 || thread.ID != first.Reference {
		t.Fatal("follow-up escaped the original thread")
	}
	if _, _, err = s.reply(ctx, db, actor, next, stale.Fingerprint); err == nil {
		t.Fatal("reply to stale conversation")
	}
	next.Body = "We received your second question."
	preview, _, err = s.reply(ctx, db, actor, next, "")
	if err != nil {
		t.Fatal(err)
	}
	_, answer, err = s.reply(ctx, db, actor, next, preview.Fingerprint)
	if err != nil || answer.State != "accepted" || len(sent) != 4 || sent[3].InReplyTo != incoming.MessageID {
		t.Fatalf("second reply: %v", err)
	}
	list, err := s.conversations(ctx, db, actor, AmandaThreadsInput{}, mock)
	if err != nil || len(list.Threads) != 1 || len(list.Threads[0].Messages) != 5 || list.Remaining != 696 || reads != 3 {
		t.Fatal("local list caused a sync or lost a turn")
	}
	count("okwhip_amanda_messages WHERE content LIKE '%order%'", 0)
	count("okwhip_bulk_mail_consent_events", 0)
	if _, err := bulkmail.RevokeConsent(ctx, db, actor, bulkmail.ConsentRevokeInput{Email: customer, Reference: "customer withdrawal", OccurredAt: time.Now().Add(-time.Minute).Unix()}); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.reply(ctx, db, actor, next, ""); err == nil {
		t.Fatal("withdrawal ignored on reply")
	}
	list, err = s.conversations(ctx, db, actor, AmandaThreadsInput{}, mock)
	if err != nil || len(list.Threads) != 1 || list.Threads[0].CanReply || list.Threads[0].BlockReason == "" {
		t.Fatal("withdrawn conversation not marked read only")
	}
	count("okwhip_outreach_deliveries", 4)
}
