package outreach

import (
	"context"
	"fmt"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/database/gdb"
)

func syntheticReplies(c outreachsmtp.AmandaCursor, replies []outreachsmtp.AmandaInbound) outreachsmtp.AmandaScan {
	if c.UIDValidity == 0 {
		c.UIDValidity = 7
	}
	c.LastUID += uint32(len(replies))
	return outreachsmtp.AmandaScan{Cursor: c, Replies: replies, Scanned: len(replies)}
}

func TestAmandaExplicitOptOut(t *testing.T) {
	for _, body := range []string{"Please unsubscribe me", "STOP", "Do not contact", "请勿再联系我", "退订，谢谢", "Remove me from your list.", "Please do not contact us again!", "退订", "请不要再联系我。", "Unsubscribe\nOn Mon, Amanda wrote:\n> Hello"} {
		if !explicitOptOut(letter{Body: body}) {
			t.Errorf("missed explicit request %q", body)
		}
	}
	for _, body := range []string{"暂时无需求", "Not interested", "Not interested\nUnsubscribe", "Please don't unsubscribe me", "Can you explain how to unsubscribe?", "Please stop by the office.", "See below\n> Unsubscribe", "Thanks\nOn Friday, Amanda wrote:\nunsubscribe", "Thanks\nFrom: Amanda\nSTOP", "Thanks\n" + outreachsmtp.AmandaFooter("url")} {
		if explicitOptOut(letter{Body: body}) {
			t.Errorf("false global block %q", body)
		}
	}
	if !holdAutomatic(letter{Body: "暂时无需求"}) || !holdAutomatic(letter{Body: "Not interested"}) {
		t.Fatal("decline reached automation")
	}
}

func TestAmandaIncrementalFeedbackPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	ctx := context.Background()
	const actor int64 = 7
	now := time.Now().UTC()
	s := amandaService{now: func() time.Time { return now }, send: func(context.Context, outreachsmtp.Message) error {
		t.Fatal("stale approval reached transport")
		return nil
	}}
	ref := func(n int) string { return fmt.Sprintf("ws-%032x", n) }
	addr := func(n int) string { return fmt.Sprintf("buyer%d@vendor.invalid", n) }
	for n := 1; n <= 4; n++ {
		exec(`INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,sent_at,evidence,actor)
 VALUES(?,?,'vendor.invalid',?,?,?,'accepted',?,'{}',7)`, ref(n), addr(n), outreachsmtp.AmandaEmail, now.Unix(), now.Unix(), now.Unix())
	}
	sync := func(batch outreachsmtp.AmandaScan) AmandaThreads {
		t.Helper()
		got, err := s.syncInbox(ctx, db, actor, func(context.Context, string, outreachsmtp.AmandaCursor, outreachsmtp.AmandaReceiptLookup) (outreachsmtp.AmandaScan, error) {
			return batch, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	incoming := func(id, body string) outreachsmtp.AmandaInbound {
		return outreachsmtp.AmandaInbound{Reference: ref(1), Sender: addr(1), MessageID: "<" + id + "@vendor.invalid>", Body: body, Subject: "Question", ReceivedAt: now.Unix()}
	}
	a := outreachsmtp.AmandaScan{Cursor: outreachsmtp.AmandaCursor{UIDValidity: 9, LastUID: 80}, Scanned: 80, Unmatched: 79, Replies: []outreachsmtp.AmandaInbound{incoming("one", "Thank you\n> Unsubscribe")}}
	if got := sync(a); got.Scanned != 80 || got.Synced != 1 {
		t.Fatalf("lost burst %+v", got)
	}
	count("okwhip_suppressions", 0)
	reply := AmandaReplyInput{ThreadID: ref(1), Body: "Updated information."}
	preview, _, err := s.reply(ctx, db, actor, reply, "")
	if err != nil {
		t.Fatal(err)
	}
	stop := incoming("two", "Please unsubscribe me")
	a.Cursor.LastUID = 81
	a.Scanned, a.Unmatched, a.Replies = 1, 0, []outreachsmtp.AmandaInbound{stop}
	sync(a)
	if _, _, err = s.reply(ctx, db, actor, reply, preview.Fingerprint); err == nil {
		t.Fatal("prior approval survived unsubscribe")
	}
	count("okwhip_mail_feedback WHERE kind='unsubscribe'", 1)
	report := func(n int, kind string) outreachsmtp.AmandaDeliveryReport {
		return outreachsmtp.AmandaDeliveryReport{Reference: ref(n), Recipient: addr(n), Kind: kind}
	}
	a.Cursor.LastUID = 85
	a.Scanned, a.Replies = 4, nil
	a.Reports = []outreachsmtp.AmandaDeliveryReport{report(2, "hard_bounce"), report(2, "hard_bounce"), report(3, "soft_bounce"), report(4, "policy_rejection")}
	sync(a)
	count("okwhip_mail_feedback WHERE kind='hard_bounce'", 1)
	count("okwhip_mail_feedback WHERE kind IN ('soft_bounce','policy_rejection')", 2)
	count("okwhip_amanda_messages WHERE direction='in'", 2)
	count("okwhip_suppressions", 2)
	count("okwhip_outreach_deliveries WHERE state='accepted'", 4)
	for n := 1; n <= 4; n++ {
		err := suppression.Check(ctx, db, addr(n))
		if (n <= 2 && !suppression.IsSuppressed(err)) || (n > 2 && err != nil) {
			t.Fatalf("cross-channel check %d: %v", n, err)
		}
	}
	status, err := AmandaInbox(ctx, db, actor, AmandaInboxInput{Action: "status"})
	if err != nil || status.UnmatchedCount != 79 || status.Unread != 2 {
		t.Fatalf("counts %+v %v", status, err)
	}
	_, err = s.syncInbox(ctx, db, actor, func(_ context.Context, _ string, c outreachsmtp.AmandaCursor, _ outreachsmtp.AmandaReceiptLookup) (outreachsmtp.AmandaScan, error) {
		if c != a.Cursor {
			t.Fatal("wrong saved high-water mark")
		}
		return a, ErrUnavailable
	})
	if err == nil {
		t.Fatal("scan failure ignored")
	}
	count("okwhip_amanda_inbox WHERE last_uid=85 AND unmatched_count=79 AND sync_error", 1)
	a = outreachsmtp.AmandaScan{Cursor: outreachsmtp.AmandaCursor{UIDValidity: 10, LastUID: 2}, Scanned: 2, Unmatched: 1, Replies: []outreachsmtp.AmandaInbound{stop}}
	sync(a)
	count("okwhip_amanda_inbox WHERE last_uid=2 AND uid_validity=10 AND unmatched_count=1 AND NOT sync_error", 1)
	count("okwhip_mail_feedback WHERE kind='unsubscribe'", 1)
	count("okwhip_suppressions", 2)
}

func TestAmandaArchivedOptOutPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	ctx := context.Background()
	const actor int64 = 7
	now := time.Now().UTC()
	s := amandaService{now: func() time.Time { return now }}
	ref := func(n int) string { return fmt.Sprintf("ws-%032x", n) }
	addr := func(n int) string { return fmt.Sprintf("buyer%d@vendor.invalid", n) }
	for n := 1; n <= 5; n++ {
		exec(`INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,sent_at,evidence,actor)
 VALUES(?,?,'vendor.invalid',?,?,?,'accepted',?,'{}',7)`, ref(n), addr(min(n, 4)), outreachsmtp.AmandaEmail, now.Unix(), now.Unix(), now.Unix())
	}
	// First four are behind a full page. #1 has disappeared from IMAP, #2
	// gets a forged unsubscribe replay, #3 a forged benign replay, #4 a
	// replay with the same ID and address but a different original thread.
	err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		for n := 1; n <= 54; n++ {
			id := fmt.Sprintf("<saved%d@vendor.invalid>", n)
			body := "Please unsubscribe me"
			if n == 2 || n > 4 {
				body = "Not interested\n> Unsubscribe"
			}
			index := n
			if n > 4 {
				index = 2
			}
			k := messageKey{actor, ref(index), ref(index), "in", inboundEvent(addr(index), id), now.Unix()}
			if ok, e := k.insert(ctx, tx, letter{MessageID: id, Subject: "Question", Body: body}); e != nil || !ok {
				return ErrUnavailable
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sync := func(replies ...outreachsmtp.AmandaInbound) {
		t.Helper()
		out, err := s.syncInbox(ctx, db, actor, func(_ context.Context, _ string, c outreachsmtp.AmandaCursor, _ outreachsmtp.AmandaReceiptLookup) (outreachsmtp.AmandaScan, error) {
			return syntheticReplies(c, replies), nil
		})
		if err != nil || out.Synced != 0 {
			t.Fatalf("archive review %v, added %d", err, out.Synced)
		}
	}
	replay := func(n, thread int, body string) outreachsmtp.AmandaInbound {
		return outreachsmtp.AmandaInbound{Reference: ref(thread), Sender: addr(n), MessageID: fmt.Sprintf("<saved%d@vendor.invalid>", n), Subject: "Question", Body: body, ReceivedAt: now.Unix()}
	}
	sync(replay(2, 2, "Unsubscribe"), replay(3, 3, "Thanks"), replay(4, 5, "Thanks"))
	count("okwhip_amanda_inbox WHERE optout_before>0", 1)
	count("okwhip_suppressions", 1)
	count("okwhip_suppressions WHERE value='buyer3@vendor.invalid'", 1)
	count("okwhip_amanda_messages WHERE direction='in'", 54)
	sync()
	count("okwhip_amanda_inbox WHERE optout_before=0", 1)
	count("okwhip_suppressions", 3)
	count("okwhip_suppressions WHERE value='buyer2@vendor.invalid'", 0)
	count("okwhip_mail_feedback WHERE kind='unsubscribe'", 3)
	sync(replay(2, 2, "Unsubscribe"), replay(3, 3, "Thanks"))
	count("okwhip_amanda_inbox WHERE optout_before=0", 1)
	count("okwhip_mail_feedback WHERE kind='unsubscribe'", 3)
	count("okwhip_amanda_preset_queue", 0)
	count("okwhip_amanda_messages", 54)
}
