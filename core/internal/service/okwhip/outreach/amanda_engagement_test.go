package outreach

import (
	"billionmail-core/internal/service/okwhip/abtracking"
	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAmandaEngagementPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	const actor int64 = 7
	ctx := context.Background()
	d := personalizedDraft()
	d.Tracking = true
	if validateDraft(d) == nil {
		t.Fatal("tracking requires HTML")
	}
	d.Design = reviewedDesign()
	d.Design.Blocks = append(d.Design.Blocks, outreachsmtp.DesignBlock{Kind: "button", Text: "Catalogue", Href: "https://okwhipwholesale.com/products/"}, outreachsmtp.DesignBlock{Kind: "button", Text: "Outside", Href: "https://other.example.com"})
	review, err := bulkmail.SubmitManualReview(ctx, db, actor, bulkmail.ManualReviewInput{Addresses: strings.Join(d.Recipients, "\n"), IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	d.ReviewID = review.ID
	var sent []outreachsmtp.Message
	// Use yesterday noon to keep this away from the UTC daily cutoff.
	now := time.Now().UTC().Truncate(24 * time.Hour).Add(-12 * time.Hour)
	s := amandaService{now: func() time.Time { return now }, send: func(_ context.Context, m outreachsmtp.Message) error { sent = append(sent, m); return nil }}
	p, err := s.preview(ctx, db, actor, d)
	if err != nil || !p.Enabled || !p.Tracking || !p.TrackingAvailable || !strings.Contains(p.Footer, outreachsmtp.AmandaTrackingNotice) {
		t.Fatalf("preview %v %s", err, p.BlockReason)
	}
	if p.TrackedSlots == nil || len(*p.TrackedSlots) != 2 || (*p.TrackedSlots)[0] != 1 || (*p.TrackedSlots)[1] != 2 {
		t.Fatal("preview coverage mismatch")
	}
	i := 0
	c := AmandaConfirm{AmandaDraft: d, Fingerprint: p.Fingerprint, Index: &i, Confirmed: true}
	c.Tracking = false
	if _, err = s.dispatch(ctx, db, actor, c); err == nil || len(sent) > 0 {
		t.Fatal("changed tracking bypassed review")
	}
	count("okwhip_amanda_tracking", 0)
	c.Tracking = true
	for i = 0; i < len(d.Recipients); i++ {
		if i > 0 {
			now = now.Add(time.Minute)
		}
		if _, err = s.dispatch(ctx, db, actor, c); err != nil {
			t.Fatal(err)
		}
		if sent[i].Tracking == nil || len(sent[i].Tracking.Clicks) != 2 || sent[i].Tracking.Clicks[3] != "" {
			t.Fatal("tracking slots")
		}
	}
	count("okwhip_amanda_tracking", 6)
	h := abtracking.AmandaHandler(db)
	load := func(token string, bot bool, target string) {
		t.Helper()
		r := httptest.NewRequest("GET", abtracking.PublicPath+"?m="+token, nil)
		r.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
		if bot {
			r.Header.Set("Purpose", "prefetch")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if target == "" && (w.Code != 200 || w.Header().Get("Content-Type") != "image/png") ||
			target != "" && (w.Code != 302 || w.Header().Get("Location") != target) {
			t.Fatalf("unexpected public response %d", w.Code)
		}
	}
	a, b := sent[0].Tracking, sent[1].Tracking
	if a.Open == b.Open || a.Clicks[1] == b.Clicks[1] {
		t.Fatal("shared tracking links")
	}
	for range 2 {
		load(a.Open, false, "")
		load(b.Clicks[1], false, d.Design.Blocks[1].Href)
	}
	load(a.Clicks[2], true, d.Design.Blocks[2].Href)
	exec("INSERT INTO okwhip_sourcing_companies (id,name) VALUES(111,'East')")
	exec("INSERT INTO okwhip_sourcing_contacts (id,company_id,email) VALUES(101,111,'buyer@east.invalid')")
	report := func() map[string]AmandaEngagementRow {
		t.Helper()
		result, err := AmandaEngagement(ctx, db, actor, AmandaSendIndexInput{})
		if err != nil || !result.Enabled || len(result.Rows) != 2 || result.Truncated {
			t.Fatalf("report %v", err)
		}
		raw, _ := json.Marshal(result)
		for _, secret := range []string{a.Open, b.Clicks[1], sent[0].UnsubscribeURL, "Hello Taylor", "credential", "token_hash"} {
			if strings.Contains(string(raw), secret) {
				t.Fatal("sensitive value in report")
			}
		}
		rows := map[string]AmandaEngagementRow{}
		for _, r := range result.Rows {
			rows[r.Recipient] = r
		}
		return rows
	}
	rows := report()
	first, second := rows[d.Recipients[0]], rows[d.Recipients[1]]
	if !first.Tracked || first.Opens != 1 || first.LastOpen == 0 || first.Automated != 1 || first.Company != "East" || first.Subject != d.Personalized[0].Subject || len(first.Links) != 2 || first.Links[1].Clicks != 0 || first.Replied || first.Suppressed {
		t.Fatalf("open %+v", first)
	}
	if !second.Tracked || second.Opens != 0 || second.LastOpen != 0 || second.Automated != 0 || len(second.Links) != 2 || second.Links[0].Label != "Chat now" || second.Links[0].URL != d.Design.Blocks[1].Href || second.Links[0].Clicks != 1 || second.Links[0].LastClick == 0 || second.Links[1].Clicks != 0 {
		t.Fatalf("click %+v", second)
	}
	exec("INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES('domain','west.invalid','test','test',1,1,'test')")
	exec("INSERT INTO okwhip_amanda_messages(actor,thread_ref,delivery_ref,direction,event_key,stamp,content) VALUES(7,?,?,'in','incoming',1,'fixture')", first.Reference, first.Reference)
	rows = report()
	if !rows[first.Recipient].Replied || rows[first.Recipient].Replies != 1 || rows[first.Recipient].RepliedAt != 1 || !rows[second.Recipient].Suppressed || rows[first.Recipient].Suppressed {
		t.Fatal("suppression or reply")
	}
	exec("INSERT INTO okwhip_mail_feedback(line,reference,kind,mailbox,stamp,actor,reason) VALUES('outreach',?,'policy_rejection',?,123,7,'ali_frequency')", second.Reference, outreachsmtp.AmandaEmail)
	st, err := s.status(ctx, db, actor, d.lookup())
	if err != nil || len(st.Receipts) != 2 || st.Receipts[0].RepliedAt != 1 || st.Receipts[0].BounceReason != "" || st.Receipts[1].BounceReason != "ali_frequency" || st.Receipts[1].BouncedAt != 123 {
		t.Fatal("review history missing outcome", err)
	}
	threads, err := AmandaConversations(ctx, db, actor, AmandaThreadsInput{View: "feedback"})
	if err != nil || len(threads.Threads) != 1 || threads.Threads[0].BounceReason != "ali_frequency" {
		t.Fatal("missing thread bounce", err)
	}
	if other, err := AmandaEngagement(ctx, db, actor+1, AmandaSendIndexInput{}); err == nil || len(other.Rows) > 0 {
		t.Fatal("non-owner")
	}
}
