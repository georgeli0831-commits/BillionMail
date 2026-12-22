package outreach

import (
	"context"
	"fmt"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/outreachsmtp"
)

func TestAmandaHistoricalReportReconciliationPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	ctx := context.Background()
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	now := time.Now().UTC()
	s := amandaService{now: func() time.Time { return now }, send: func(context.Context, outreachsmtp.Message) error { t.Fatal("history invoked SMTP"); return nil }}
	exec("INSERT INTO okwhip_amanda_inbox(actor,uid_validity,last_uid,unmatched_count) VALUES(7,8,100,40)")
	ref := func(i int) string { return fmt.Sprintf("ws-%032x", i) }
	addr := func(i int) string { return fmt.Sprintf("customer%d@example.invalid", i) }
	seed := func(i, who int) {
		exec(`INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,sent_at,evidence,actor)
  VALUES(?,?,'example.invalid',?,1,1,'accepted',?,'{"amanda_review_id":1,"confirmed":true,"step":1}',7)`, ref(i), addr(who), outreachsmtp.AmandaEmail, now.Unix()-500+int64(i))
	}
	var reports []outreachsmtp.AmandaDeliveryReport
	for i := 1; i <= 95; i++ {
		seed(i, i)
		if i > 33 {
			continue
		}
		kind, reason := "policy_rejection", "ali_frequency"
		switch {
		case i == 33:
			kind, reason = "soft_bounce", "needs_review"
		case i == 32:
			kind, reason = "hard_bounce", "invalid_domain"
		case i > 26:
			kind, reason = "hard_bounce", "invalid_address"
		case i > 21:
			reason = "ali_spam"
		}
		reports = append(reports, outreachsmtp.AmandaDeliveryReport{UID: uint32(i), Reference: ref(i), Recipient: addr(i), Kind: kind, Reason: reason})
	}
	run := func(actor int64, scan outreachsmtp.AmandaScan) error {
		return s.backfillReports(ctx, db, actor, func(_ context.Context, _ string, c outreachsmtp.AmandaCursor, lookup outreachsmtp.AmandaReceiptLookup) (outreachsmtp.AmandaScan, error) {
			if c.UIDValidity != 8 || actor != 7 {
				t.Fatal("wrong owner or cursor")
			}
			if v, e := lookup(ref(1)); e != nil || v != addr(1) {
				t.Fatal("lookup")
			}
			return scan, nil
		})
	}
	scan := outreachsmtp.AmandaScan{Scanned: 40, Cursor: outreachsmtp.AmandaCursor{UIDValidity: 8, LastUID: 100}, Reports: reports, Unmatched: 7}
	if err := run(8, scan); err != nil {
		t.Fatal(err)
	}
	invalid := scan
	invalid.Cursor.UIDValidity = 9
	if run(7, invalid) == nil {
		t.Fatal("accepted reset")
	}
	count("okwhip_mail_feedback", 0)
	fail := scan
	fail.Reports = append([]outreachsmtp.AmandaDeliveryReport(nil), reports...)
	fail.Reports[32].Reason = "untrusted"
	if run(7, fail) == nil {
		t.Fatal("invalid batch committed")
	}
	count("okwhip_mail_feedback", 0)
	count("okwhip_suppressions", 0)
	first := outreachsmtp.AmandaScan{Scanned: 20, Cursor: outreachsmtp.AmandaCursor{UIDValidity: 8, LastUID: 20}, Reports: reports[:20], More: true}
	if err := run(7, first); err != nil {
		t.Fatal(err)
	}
	count("okwhip_amanda_inbox WHERE last_uid=100 AND ali_history_uid=20 AND NOT ali_history_done AND unmatched_count=20", 1)
	last := scan
	last.Reports = reports[20:]
	last.Scanned = 20
	if err := run(7, last); err != nil {
		t.Fatal(err)
	}
	if err := run(7, scan); err != nil {
		t.Fatal(err)
	}
	count("okwhip_amanda_inbox WHERE last_uid=100 AND ali_history_done AND unmatched_count=7", 1)
	count("okwhip_mail_feedback", 33)
	count("okwhip_suppressions", 6)
	count("okwhip_amanda_preset_queue", 0)
	count("okwhip_outreach_deliveries WHERE state='accepted'", 95)
	st, err := s.status(ctx, db, 7, AmandaLookup{})
	if err != nil || !st.BatchPaused || st.PauseVersion <= 0 {
		t.Fatal("batch protection failed", err)
	}
	check := func(wantRows int) {
		t.Helper()
		engagement, err := AmandaEngagement(ctx, db, 7, AmandaSendIndexInput{})
		if err != nil || len(engagement.Rows) != wantRows {
			t.Fatal("history not available", err, len(engagement.Rows))
		}
		counters := map[string]int{}
		for _, v := range engagement.Rows {
			if v.Tracked || v.Opens != 0 || v.Replies != 0 || v.RepliedAt != 0 || v.BounceReason != "" && v.BouncedAt != now.Unix() {
				t.Fatal("unsubstantiated observation")
			}
			if v.Suppressed != (v.BounceReason == "invalid_address" || v.BounceReason == "invalid_domain") {
				t.Fatal("provider refusal confused with a contact suppression")
			}
			counters[v.BounceReason]++
		}
		if counters["ali_frequency"] != 21 || counters["ali_spam"] != 5 || counters["invalid_address"] != 5 || counters["invalid_domain"] != 1 || counters["needs_review"] != 1 || counters[""] != wantRows-33 {
			t.Fatalf("bad counts %v", counters)
		}
		idx, err := AmandaSendIndex(ctx, db, 7, AmandaSendIndexInput{})
		if err != nil || len(idx.Rows) != 95 {
			t.Fatal("missing index", err)
		}
		filtered := 0
		for _, v := range idx.Rows {
			if v.BounceReason != "" {
				filtered++
			}
		}
		if filtered != 33-(wantRows-95) {
			t.Fatal("stale bounce copied to later submission", filtered)
		}
	}
	check(95)
	seed(96, 1)
	check(96)
}
