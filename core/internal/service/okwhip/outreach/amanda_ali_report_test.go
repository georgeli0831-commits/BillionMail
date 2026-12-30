package outreach

import (
	"context"
	"fmt"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/outreachsmtp"
)

// Distinct one-recipient receipts for the same address must never be
// conflated. A UID reset is allowed to replay a notice, not duplicate it.
func TestAmandaAliFeedbackPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	ctx := context.Background()
	now := time.Now().UTC()
	s := amandaService{now: func() time.Time { return now }}
	ref := func(n int) string { return fmt.Sprintf("ws-%032x", n) }
	addr := func(n int) string { return fmt.Sprintf("buyer%d@vendor.invalid", n) }
	for n := 1; n <= 6; n++ {
		exec(`INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,sent_at,evidence,actor)
 VALUES(?,?,'vendor.invalid',?,?,?,'accepted',?,'{}',7)`, ref(n), addr(min(n, 5)), outreachsmtp.AmandaEmail, now.Unix(), now.Unix(), now.Unix())
	}
	exec(`UPDATE okwhip_outreach_deliveries SET evidence='{"channel":"directmail"}' WHERE reference=?`, ref(6))
	// A generic refusal arrived first. Another unrelated hold was then
	// acknowledged. A later, precise AliMail notice must still surface.
	exec("UPDATE okwhip_outreach_deliveries SET evidence='{\"amanda_review_id\":7}' WHERE reference=?", ref(1))
	exec("INSERT INTO okwhip_mail_feedback(line,reference,kind,mailbox,stamp,actor) VALUES('outreach',?,'policy_rejection',?,?,7)", ref(1), outreachsmtp.AmandaEmail, now.Unix()-1)
	exec("INSERT INTO okwhip_amanda_pacing(actor,stamp,interval_seconds,resumed_through) SELECT 7,?,180,MAX(id) FROM okwhip_mail_feedback", now.Unix())
	var version int64
	reports := []outreachsmtp.AmandaDeliveryReport{
		{Reference: ref(1), Recipient: addr(1), Kind: "policy_rejection", Reason: "ali_frequency"},
		{Reference: ref(2), Recipient: addr(2), Kind: "policy_rejection", Reason: "ali_spam"},
		{Reference: ref(3), Recipient: addr(3), Kind: "hard_bounce", Reason: "invalid_address"},
		{Reference: ref(4), Recipient: addr(4), Kind: "hard_bounce", Reason: "invalid_domain"},
		{Reference: ref(5), Recipient: addr(5), Kind: "soft_bounce", Reason: "needs_review"},
		{Reference: ref(5), Recipient: addr(1), Kind: "hard_bounce", Reason: "invalid_address"},
		{Reference: ref(6), Recipient: addr(5), Kind: "hard_bounce", Reason: "invalid_address", UID: 7},
	}
	sync := func(validity uint32) error {
		_, err := s.syncInbox(ctx, db, 7, func(context.Context, string, outreachsmtp.AmandaCursor, outreachsmtp.AmandaReceiptLookup) (outreachsmtp.AmandaScan, error) {
			return outreachsmtp.AmandaScan{Cursor: outreachsmtp.AmandaCursor{UIDValidity: validity, LastUID: 7}, Scanned: 7, Reports: reports}, nil
		})
		return err
	}
	for _, validity := range []uint32{7, 8} {
		if err := sync(validity); err != nil {
			t.Fatal(err)
		}
		count("okwhip_mail_feedback", 5)
		for _, r := range reports[:5] {
			count(fmt.Sprintf("okwhip_mail_feedback WHERE line='outreach' AND reference='%s' AND reason='%s' AND kind='%s'", r.Reference, r.Reason, r.Kind), 1)
		}
		st, err := s.status(ctx, db, 7, AmandaLookup{})
		if err != nil || !st.BatchPaused || st.PauseVersion == 0 || (version != 0 && version != st.PauseVersion) {
			t.Fatal("late policy report lost, or replay advanced pause", err, st.PauseVersion)
		}
		version = st.PauseVersion
		count("okwhip_suppressions", 2)
		count("okwhip_amanda_messages", 0)
		count("okwhip_outreach_deliveries WHERE state='accepted'", 6)
	}
	reports[5].Recipient = addr(5)
	reports[5].Reason = "ali_frequency"
	if err := sync(9); err == nil {
		t.Fatal("inconsistent provider reason accepted")
	}
	count("okwhip_amanda_inbox WHERE uid_validity=8", 1)
	count("okwhip_suppressions", 2)
}
