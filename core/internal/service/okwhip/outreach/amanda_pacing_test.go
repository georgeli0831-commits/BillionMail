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

func TestAmandaPaceInput(t *testing.T) {
	n := 60
	for _, bad := range []AmandaLimitChange{
		{IntervalSeconds: &n}, {IntervalSeconds: &n, DailyLimit: &n, Confirmed: true},
		{Confirmed: true, Resume: true}, {Confirmed: true, PauseVersion: 1, DailyLimit: &n},
		{Confirmed: true, Resume: true, PauseVersion: 2, IntervalSeconds: &n},
	} {
		if ok, err := SetAmandaLimit(context.Background(), nil, 7, bad); ok || err == nil || err == ErrUnavailable {
			t.Fatal("invalid pacing action reached the transaction")
		}
	}
	for _, n = range []int{-1, 0, 9, 601} {
		if ok, err := SetAmandaLimit(context.Background(), nil, 7, AmandaLimitChange{IntervalSeconds: &n, Confirmed: true}); ok || err != errPaceInput {
			t.Fatalf("invalid interval %d", n)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if (amandaService{}).waitScheduled(ctx, time.Hour) != context.Canceled {
		t.Fatal("server shutdown did not interrupt pacing")
	}
}

func TestAmandaPacePostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	const actor int64 = 7
	ctx := context.Background()
	now := time.Date(2030, 1, 7, 12, 0, 0, 900000000, time.UTC)
	calls := 0
	s := amandaService{
		now:  func() time.Time { return now },
		send: func(context.Context, outreachsmtp.Message) error { calls++; return nil },
	}
	status := func() AmandaStatus {
		t.Helper()
		v, err := s.status(ctx, db, actor, AmandaLookup{})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if st := status(); st.IntervalSeconds != 60 || st.BatchPaused || st.NextSendAt != 0 || st.PauseVersion != 0 || !st.Enabled {
		t.Fatal("incorrect initial status", st)
	}
	interval := 10
	change := AmandaLimitChange{IntervalSeconds: &interval, Confirmed: true}
	if ok, _ := SetAmandaLimit(ctx, db, actor+1, change); ok {
		t.Fatal("other user set pace")
	}
	if ok, err := SetAmandaLimit(ctx, db, actor, change); !ok || err != nil {
		t.Fatal(err)
	}
	count("okwhip_amanda_limits", 0)
	d := personalizedDraft()
	list, err := bulkmail.SubmitManualReview(ctx, db, actor, bulkmail.ManualReviewInput{Addresses: strings.Join(d.Recipients, "\n"), IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	d.ReviewID = list.ID
	p, err := s.preview(ctx, db, actor, d)
	if err != nil || !p.Enabled || p.IntervalSeconds != interval {
		t.Fatal("preview", err)
	}
	i := 0
	c := AmandaConfirm{AmandaDraft: d, Confirmed: true, Fingerprint: p.Fingerprint, Index: &i}
	r, err := s.dispatch(ctx, db, actor, c)
	if err != nil || r.State != "accepted" || r.NextSendAt != now.Unix()+11 || r.NextSendAt != status().NextSendAt || r.IntervalSeconds != 10 {
		t.Fatal("missing pacing receipt", r, err)
	}
	i = 1
	now = now.Add(9500 * time.Millisecond)
	if _, err = s.dispatch(ctx, db, actor, c); err != errBatchInterval || calls != 1 {
		t.Fatal("rounding allowed early send", err)
	}
	count("okwhip_outreach_deliveries", 1)
	count("okwhip_unsubscribe_tokens", 1)
	interval = 600
	if ok, err := SetAmandaLimit(ctx, db, actor, change); !ok || err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Second)
	if _, err = s.dispatch(ctx, db, actor, c); err != errBatchInterval || calls != 1 {
		t.Fatal("changed pace ignored", err)
	}
	// Simulate trusted feedback arriving while waiting between envelopes.
	insert := func(ref, reason string) {
		exec(`INSERT INTO okwhip_mail_feedback(line,reference,mailbox,actor,stamp,kind,reason)
 VALUES('outreach',?,?,7,?,'policy_rejection',?)`, ref, outreachsmtp.AmandaEmail, now.Unix(), reason)
	}
	insert(r.Reference, "ali_frequency")
	paused := status()
	if paused.Enabled || !paused.BatchPaused || paused.PauseVersion <= 0 || !strings.Contains(paused.PauseReason, "频率") {
		t.Fatal(paused)
	}
	now = now.Add(time.Hour)
	if _, err = s.dispatch(ctx, db, actor, c); err != ErrPaused || calls != 1 {
		t.Fatal("pause expired", err)
	}
	interval = 20
	if ok, err := SetAmandaLimit(ctx, db, actor, change); !ok || err != nil || !status().BatchPaused {
		t.Fatal("editing pace resumed batch", err)
	}
	resume := AmandaLimitChange{Confirmed: true, Resume: true, PauseVersion: paused.PauseVersion}
	if ok, _ := SetAmandaLimit(ctx, db, actor+1, resume); ok {
		t.Fatal("other actor resumed")
	}
	exec(`INSERT INTO okwhip_amanda_schedules(actor,send_at,created_at,updated_at,state,total,payload,proof_hash)
 VALUES(7,1000,1,1,'pending',1,'fixture','fixture')`)
	exec(`INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,sent_at,evidence,actor)
 SELECT 'sample-'||i,'test'||i||'@sample.invalid','sample.invalid',?,1,1,'accepted',1,'{"amanda_review_id":7}',7 FROM generate_series(1,4) i`, outreachsmtp.AmandaEmail)
	insert("sample-1", "ali_spam")
	if ok, e := SetAmandaLimit(ctx, db, actor, resume); ok || e != errPauseChanged {
		t.Fatal("stale resume", e)
	}
	count("okwhip_amanda_schedules WHERE state='pending'", 1)
	resume.PauseVersion = status().PauseVersion
	if ok, e := SetAmandaLimit(ctx, db, actor, resume); !ok || e != nil || status().BatchPaused || status().IntervalSeconds != 20 {
		t.Fatal("owner resume", e)
	}
	count("okwhip_amanda_schedules WHERE state='stopped'", 1)
	if ok, _ := SetAmandaLimit(ctx, db, actor, resume); ok {
		t.Fatal("resume replay")
	}
	if _, err = s.dispatch(ctx, db, actor, c); err == nil || calls != 1 {
		t.Fatal("replayed pre-hold approval")
	}
	for j := 1; j <= 3; j++ {
		exec(`INSERT INTO okwhip_mail_feedback(line,reference,mailbox,actor,stamp,kind)
 VALUES('outreach','sample-'||?::text,?,7,?,'soft_bounce')`, j, outreachsmtp.AmandaEmail, now.Unix())
		if got := status(); !got.Enabled || got.BatchPaused || got.PauseVersion != 0 || got.Bounce24h != j {
			t.Fatal("ordinary bounces must only update the warning", j, got)
		}
	}
	// Duplicate feedback kinds for the same envelope are one failure.
	exec("INSERT INTO okwhip_mail_feedback(line,reference,mailbox,actor,stamp,kind) VALUES('outreach','sample-2',?,7,?,'hard_bounce')", outreachsmtp.AmandaEmail, now.Unix())
	if got := status(); got.Bounce24h != 3 || got.BatchPaused || !got.Enabled {
		t.Fatal("duplicate warning or sender paused", got)
	}
	now = now.Add(24 * time.Hour)
	if got := status(); got.Bounce24h != 0 || got.BatchPaused || !got.Enabled {
		t.Fatal("expired warning or unexpected pause", got)
	}
	count("okwhip_suppressions", 0)
	count("okwhip_amanda_limits", 0)
	count("okwhip_unsubscribe_tokens", 1)
}

func TestAmandaPaceSchedulerFeedbackPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	const actor int64 = 7
	ctx := context.Background()
	exec("CREATE TABLE account (account_id bigint,status int)")
	exec("CREATE TABLE role (role_id bigint,status int,role_name text)")
	exec("CREATE TABLE account_role(account_id bigint,role_id bigint)")
	exec("INSERT INTO account VALUES (7,1)")
	exec("INSERT INTO role VALUES(1,1,'admin')")
	exec("INSERT INTO account_role VALUES(7,1)")
	now := time.Date(2030, 1, 7, 12, 0, 0, 0, time.UTC)
	calls := 0
	s := amandaService{now: func() time.Time { return now },
		send: func(context.Context, outreachsmtp.Message) error { calls++; return nil },
		wait: func(_ context.Context, d time.Duration) error {
			if d > 30*time.Second || d <= 0 {
				t.Fatal("bad delay", d)
			}
			now = now.Add(d)
			exec(`INSERT INTO okwhip_mail_feedback(line,reference,mailbox,actor,stamp,kind,reason)
 SELECT 'outreach',reference,mailbox,7,?,'policy_rejection','ali_spam' FROM okwhip_outreach_deliveries`, now.Unix())
			return nil
		},
	}
	d := personalizedDraft()
	list, err := bulkmail.SubmitManualReview(ctx, db, actor, bulkmail.ManualReviewInput{Addresses: strings.Join(d.Recipients, "\n"), IdempotencyKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	d.ReviewID = list.ID
	d.SendAt = now.Add(time.Hour).Unix()
	p, err := s.preview(ctx, db, actor, d)
	if err != nil || !p.Enabled {
		t.Fatal("preview", err)
	}
	if _, err = s.schedule(ctx, db, actor, AmandaScheduleRequest{Action: "create", Draft: &d, Fingerprint: p.Fingerprint, Confirmed: true}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Hour)
	s.runScheduled(ctx, db, actor)
	s.runScheduled(ctx, db, actor)
	if calls != 1 {
		t.Fatal("scheduler continued after spam block", calls)
	}
	count("okwhip_outreach_deliveries", 1)
	count("okwhip_amanda_schedules WHERE state='stopped' AND accepted=1", 1)
}
