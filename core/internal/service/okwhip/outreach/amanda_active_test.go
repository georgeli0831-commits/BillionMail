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

func TestAmandaActiveApproval(t *testing.T) {
	start := time.Unix(1900000000, 0)
	exp := start.Add(amandaTTL).Unix()
	proof := fmt.Sprint(exp) + "." + strings.Repeat("0", 64)
	row := func(i int, at time.Time) AmandaReceipt {
		return AmandaReceipt{Reference: amandaReference(proof, i), State: "accepted", SentAt: at.Unix(), startedAt: at.Unix(), finishedAt: at.Unix()}
	}
	end := start.Add(6 * time.Hour)
	st := AmandaStatus{IntervalSeconds: 600, Receipts: []AmandaReceipt{row(0, start), row(36, end)}}
	for _, tc := range []struct {
		i  int
		at time.Time
		ok bool
	}{
		{0, start, true}, {0, start.Add(amandaTTL), false},
		{1, start.Add(10 * time.Minute), true}, {1, start.Add(70 * time.Minute), false},
		{37, end.Add(10 * time.Minute), true}, {37, end.Add(70*time.Minute - time.Second), true},
		{37, end.Add(70 * time.Minute), false}, {38, end.Add(10 * time.Minute), false},
	} {
		got, _, err := st.manualWindow(proof, tc.i, tc.at)
		if (err == nil) != tc.ok || (tc.ok && got != exp) {
			t.Fatal(tc, got, err)
		}
	}
	// A different batch cannot refresh a stale run. Even a fresh tail must
	// trace back to a first envelope started within the original preview.
	st.Receipts = append(st.Receipts, AmandaReceipt{Reference: "unrelated", State: "accepted", SentAt: end.Unix() + 4200, finishedAt: end.Unix() + 4200})
	if _, _, err := st.manualWindow(proof, 37, end.Add(70*time.Minute)); err == nil {
		t.Fatal("unrelated receipt renewed proof")
	}
	st.Receipts[0].startedAt = exp
	if _, _, err := st.manualWindow(proof, 37, end); err == nil {
		t.Fatal("late first reservation")
	}
}

func TestAmandaActiveSchedulePostgres(t *testing.T) {
	for _, cutoff := range []bool{false, true} {
		t.Run(fmt.Sprint("cutoff=", cutoff), func(t *testing.T) {
			db, exec, count := amandaFixture(t)
			ctx := context.Background()
			t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
			now := time.Date(2030, 1, 7, 9, 0, 0, 0, time.UTC)
			exec("CREATE TABLE account (account_id bigint,status int)")
			exec("CREATE TABLE role (role_id bigint,status int,role_name text)")
			exec("CREATE TABLE account_role(account_id bigint,role_id bigint)")
			exec("INSERT INTO account VALUES (7,1)")
			exec("INSERT INTO role VALUES(1,1,'admin')")
			exec("INSERT INTO account_role VALUES(7,1)")
			exec("INSERT INTO okwhip_amanda_limits(actor,stamp,daily_limit) VALUES (7,?,100)", now.Unix())
			exec("INSERT INTO okwhip_amanda_pacing(actor,stamp,interval_seconds,resumed_through) VALUES (7,?,600,0)", now.Unix())
			start := now.Add(time.Hour)
			d := AmandaDraft{SendAt: start.Unix(), Subject: "Requested catalog", Body: "Requested details", BatchReviewed: true}
			for i := 0; i < 27; i++ {
				d.Recipients = append(d.Recipients, fmt.Sprintf("active-%02d@fixture.invalid", i))
			}
			r, err := bulkmail.SubmitManualReview(ctx, db, 7, bulkmail.ManualReviewInput{Addresses: strings.Join(d.Recipients, "\n"), IdempotencyKey: uuid.NewString()})
			if err != nil {
				t.Fatal(err)
			}
			d.ReviewID = r.ID
			want, state := 27, "completed"
			if cutoff {
				d.StopAt = start.Add(250 * time.Minute).Unix()
				want, state = 25, "stopped"
			}
			calls := 0
			s := amandaService{now: func() time.Time { return now }, wait: func(_ context.Context, delay time.Duration) error { now = now.Add(delay); return nil },
				send: func(_ context.Context, m outreachsmtp.Message) error {
					if calls >= want || m.To != d.Recipients[calls] || !now.Equal(start.Add(time.Duration(calls)*10*time.Minute)) {
						t.Fatalf("unexpected envelope %d at %s", calls, now)
					}
					calls++
					return nil
				}}
			p, err := s.preview(ctx, db, 7, d)
			if err != nil || !p.Enabled {
				t.Fatal("preview", err, p.BlockReason)
			}
			if _, err = s.schedule(ctx, db, 7, AmandaScheduleRequest{Action: "create", Confirmed: true, Draft: &d, Fingerprint: p.Fingerprint}); err != nil {
				t.Fatal(err)
			}
			now = start
			s.runScheduled(ctx, db, 7)
			s.runScheduled(ctx, db, 7)
			if calls != want {
				t.Fatalf("got %d calls, want %d", calls, want)
			}
			count(fmt.Sprintf("okwhip_amanda_schedules WHERE state='%s' AND accepted=%d", state, want), 1)
			count("okwhip_outreach_deliveries", want)
		})
	}
}
