package outreach

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"github.com/google/uuid"
)

func TestAmandaScheduleTime(t *testing.T) {
	now := time.Unix(1900000000, 0)
	for _, s := range []int64{-1, 0, 59, 60, 30 * 86400, 30*86400 + 1} {
		if validScheduleTime(now, now.Unix()+s) != (s >= 60 && s <= 30*86400) {
			t.Fatalf("boundary %d", s)
		}
	}
	for _, enabled := range []bool{true, false} {
		a := amandaSnapshot{now: now, status: AmandaStatus{Enabled: enabled, Remaining: 1, DailyLimit: 8}}
		a.projectQuota(now.Unix() + 86400)
		if a.status.Enabled != enabled || a.status.Remaining != 8 {
			t.Fatal("quota projection changed a hold")
		}
	}
}

func TestAmandaSchedulePostgres(t *testing.T) {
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
	var mu sync.Mutex
	var sent []outreachsmtp.Message
	var failure error
	s := amandaService{now: func() time.Time { mu.Lock(); defer mu.Unlock(); return now },
		wait: func(_ context.Context, d time.Duration) error {
			mu.Lock()
			defer mu.Unlock()
			now = now.Add(d)
			return nil
		}, send: func(_ context.Context, m outreachsmtp.Message) error {
			mu.Lock()
			defer mu.Unlock()
			sent = append(sent, m)
			return failure
		}}
	limit := 30
	changeLimit := func(n int) {
		if _, err := SetAmandaLimit(ctx, db, actor, AmandaLimitChange{DailyLimit: &n, Confirmed: true}); err != nil {
			t.Fatal(err)
		}
	}
	changeLimit(limit)
	run := func() { s.runScheduled(ctx, db, actor) }
	schedule := func(in AmandaScheduleRequest) AmandaScheduleResult {
		t.Helper()
		out, err := s.schedule(ctx, db, actor, in)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	check := func(id int64, state string, accepted int, attempts int) {
		t.Helper()
		if len(sent) != attempts {
			t.Fatalf("unexpected SMTP calls %d, want %d", len(sent), attempts)
		}
		for _, item := range schedule(AmandaScheduleRequest{Action: "list"}).Items {
			if item.ID == id {
				if item.State != state || item.Accepted != accepted {
					t.Fatalf("expected %s, %d accepted, got %+v", state, accepted, item)
				}
				return
			}
		}
		t.Fatal("job missing")
	}
	makeRequest := func(tag string, n int, delay time.Duration) AmandaScheduleRequest {
		t.Helper()
		var emails []string
		var copies []AmandaPersonalized
		for i := 0; i < n; i++ {
			address := fmt.Sprintf("%s%d@fixture.invalid", tag, i)
			emails = append(emails, address)
			copies = append(copies, AmandaPersonalized{Recipient: address, Subject: "Sample " + tag, Body: fmt.Sprintf("Dear contact %d, private copy", i)})
		}
		r, err := bulkmail.SubmitManualReview(ctx, db, actor, bulkmail.ManualReviewInput{Addresses: strings.Join(emails, "\n"), IdempotencyKey: uuid.NewString()})
		if err != nil {
			t.Fatal(err)
		}
		d := AmandaDraft{ReviewIDs: []int64{r.ID}, ReviewID: r.ID, Recipients: emails, Personalized: copies, BatchReviewed: true, Subject: "Private sample", Body: "Personal greeting", SendAt: now.Add(delay).Unix()}
		p, err := s.preview(ctx, db, actor, d)
		if err != nil || p.SendAt != d.SendAt || !p.Enabled {
			t.Fatalf("preview not available %v %s", err, p.BlockReason)
		}
		return AmandaScheduleRequest{Action: "create", Confirmed: true, Fingerprint: p.Fingerprint, Draft: &d}
	}
	first := makeRequest("buyer", 5, time.Hour)
	first.Draft.Design = reviewedDesign()
	first.Draft.Tracking = true
	reviewed, err := s.preview(ctx, db, actor, *first.Draft)
	if err != nil || !reviewed.Tracking {
		t.Fatal("tracked schedule preview", err)
	}
	first.Fingerprint = reviewed.Fingerprint
	first.Draft.Tracking = false
	if _, err := s.schedule(ctx, db, actor, first); err == nil {
		t.Fatal("tracking changed after review")
	}
	first.Draft.Tracking = true
	zero := 0
	if _, err := s.dispatch(ctx, db, actor, AmandaConfirm{AmandaDraft: *first.Draft, Fingerprint: first.Fingerprint, Index: &zero, Confirmed: true}); err == nil {
		t.Fatal("scheduled preview usable for immediate dispatch")
	}
	if _, err := s.schedule(ctx, db, actor+1, first); err == nil {
		t.Fatal("wrong actor")
	}
	bad := first
	bad.Confirmed = false
	if _, err := s.schedule(ctx, db, actor, bad); err == nil {
		t.Fatal("missing confirmation")
	}
	first.Draft.SendAt++
	if _, err := s.schedule(ctx, db, actor, first); err == nil {
		t.Fatal("unsigned change in time")
	}
	first.Draft.SendAt--
	first.Draft.Body += "!"
	if _, err := s.schedule(ctx, db, actor, first); err == nil {
		t.Fatal("unsigned change in body")
	}
	first.Draft.Body = "Personal greeting"
	id := schedule(first).ID
	if id <= 0 || schedule(first).ID != id {
		t.Fatal("duplicate submission")
	}
	overlap := makeRequest("buyer", 1, 2*time.Hour)
	if _, err := s.schedule(ctx, db, actor, overlap); err != ErrScheduleOverlap {
		t.Fatal("duplicate pending recipient", err)
	}
	count("okwhip_amanda_schedules WHERE payload LIKE '%private%' OR payload LIKE '%fixture.invalid%'", 0)
	count("okwhip_outreach_deliveries", 0)
	cancelled := makeRequest("cancel", 1, time.Hour)
	cid := schedule(cancelled).ID
	cancel := AmandaScheduleRequest{Action: "cancel", ID: cid}
	if _, err := s.schedule(ctx, db, actor+1, cancel); err == nil {
		t.Fatal("other actor cancelled")
	}
	schedule(cancel)
	if _, err := s.schedule(ctx, db, actor, cancelled); err == nil {
		t.Fatal("cancelled preview replay")
	}
	now = now.Add(time.Hour - time.Second)
	run()
	check(id, "pending", 0, 0)
	count("okwhip_amanda_tracking", 0)
	now = now.Add(time.Second)
	var wg sync.WaitGroup
	for range 3 {
		wg.Add(1)
		go func() { defer wg.Done(); run() }()
	}
	wg.Wait()
	run()
	check(id, "completed", 5, 5)
	count("okwhip_amanda_tracking", 10)
	check(cid, "cancelled", 0, 5)
	for i, m := range sent {
		if m.Tracking == nil || m.Tracking.Open == "" || m.Tracking.Clicks[1] == "" {
			t.Fatal("lost tracking in scheduler")
		}
		copy := first.Draft.Personalized[i]
		if m.To != copy.Recipient || m.Body != copy.Body || m.Subject != copy.Subject || m.UnsubscribeURL == "" {
			t.Fatal("wrong personalized envelope")
		}
	}
	count("okwhip_outreach_deliveries WHERE state='accepted'", 5)
	held := schedule(makeRequest("hold", 1, time.Hour)).ID
	exec("INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES('email','hold0@fixture.invalid','test','test',1,1,'fixture')")
	now = now.Add(time.Hour)
	run()
	check(held, "stopped", 0, 5)
	off := schedule(makeRequest("disabled", 1, time.Hour)).ID
	exec("UPDATE account SET status=0")
	now = now.Add(time.Hour)
	run()
	exec("UPDATE account SET status=1")
	check(off, "stopped", 0, 5)
	late := schedule(makeRequest("late", 1, time.Hour)).ID
	now = now.Add(2 * time.Hour)
	run()
	check(late, "stopped", 0, 5)
	old := makeRequest("stale", 1, time.Hour)
	now = now.Add(15 * time.Minute)
	if _, err := s.schedule(ctx, db, actor, old); err == nil {
		t.Fatal("expired preview scheduled")
	}
	corrupt := schedule(makeRequest("corrupt", 1, time.Hour)).ID
	exec("UPDATE okwhip_amanda_schedules SET payload='invalid' WHERE id=?", corrupt)
	now = now.Add(time.Hour)
	run()
	check(corrupt, "stopped", 0, 5)
	crashed := schedule(makeRequest("interrupted", 1, time.Hour)).ID
	now = now.Add(time.Hour)
	if _, ok := s.takeScheduled(ctx, db, actor); !ok {
		t.Fatal("claim failed")
	}
	if _, err := s.schedule(ctx, db, actor, AmandaScheduleRequest{Action: "cancel", ID: crashed}); err == nil {
		t.Fatal("running job cancelled")
	}
	now = now.Add(5 * time.Minute)
	run()
	check(crashed, "stopped", 0, 5)
	changeLimit(6)
	quota := schedule(makeRequest("quota", 1, time.Hour)).ID
	used := schedule(makeRequest("used", 1, 30*time.Minute)).ID
	now = now.Add(30 * time.Minute)
	run()
	check(used, "completed", 1, 6)
	now = now.Add(30 * time.Minute)
	run()
	check(quota, "stopped", 0, 6)
	// Today's credit is exhausted. Another UTC day may be booked, with a
	// live quota check on dispatch. Uncertain acceptance stops the whole job.
	unknown := schedule(makeRequest("result", 2, 24*time.Hour)).ID
	now = now.Add(24 * time.Hour)
	failure = outreachsmtp.ErrUnknown
	run()
	run()
	check(unknown, "stopped", 0, 7)
	count("okwhip_outreach_deliveries WHERE state='unknown'", 1)
}
