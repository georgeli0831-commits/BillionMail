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

func TestAmandaPrefixNeverGuesses(t *testing.T) {
	recipient := "test@example.invalid"
	good := AmandaReceipt{Reference: amandaReference("proof", 0), Recipient: recipient, State: "rejected", FailureReason: "invalid_address"}
	if _, n, err := checkedPrefix([]AmandaReceipt{good}, "proof", []string{recipient}); err != nil || n != 1 {
		t.Fatalf("invalid skip: %d %v", n, err)
	}
	for _, edit := range []func(*AmandaReceipt){
		func(r *AmandaReceipt) { r.Reference = amandaReference("other", 0) },
		func(r *AmandaReceipt) { r.Recipient = "other@example.invalid" },
		func(r *AmandaReceipt) { r.State = "unknown" },
		func(r *AmandaReceipt) { r.State = "sending" },
		func(r *AmandaReceipt) { r.SentAt = 1 },
		func(r *AmandaReceipt) { r.FailureReason = ""; r.BounceReason = "invalid_address" },
		func(r *AmandaReceipt) { r.FailureReason = "transport" },
		func(r *AmandaReceipt) { r.FailureReason = "ali_frequency" },
		func(r *AmandaReceipt) { r.FailureReason = "ali_spam" },
	} {
		r := good
		edit(&r)
		if _, _, err := checkedPrefix([]AmandaReceipt{r}, "proof", []string{recipient}); err == nil {
			t.Fatal("unconfirmed prefix accepted", r)
		}
	}
}

// Two sheets, one interruption, a fresh approval for untouched recipients,
// and a second interruption at the normal four-hour proof deadline. Only
// the recording sink sees the generated .invalid fixture addresses.
func TestAmandaResumeHundredPostgres(t *testing.T) {
	db, exec, count := amandaFixture(t)
	ctx := context.Background()
	t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
	const actor int64 = 7
	now := time.Date(2030, 1, 7, 9, 0, 0, 0, time.UTC)
	exec("INSERT INTO okwhip_amanda_limits(actor,stamp,daily_limit) VALUES (7,?,100)", now.Unix())
	exec("INSERT INTO okwhip_amanda_pacing(actor,stamp,interval_seconds,resumed_through) VALUES (7,?,180,0)", now.Unix())
	attempts := map[string]int{}
	n := 0
	s := amandaService{now: func() time.Time { return now }, send: func(_ context.Context, m outreachsmtp.Message) error {
		n++
		attempts[m.To]++
		if attempts[m.To] != 1 || !strings.HasSuffix(m.To, "@fixture.invalid") || m.Design == nil || m.Subject != fmt.Sprintf("Catalog %d", n) {
			t.Fatalf("duplicate, lost design, or wrong copy at %d", n)
		}
		if n == 10 {
			return outreachsmtp.ErrRejected
		}
		return nil
	}}
	d := AmandaDraft{Subject: "Catalog", Body: "Requested details", Design: reviewedDesign(), Tracking: true, BatchReviewed: true}
	for i := 1; i <= 100; i++ {
		addr := fmt.Sprintf("person%03d@fixture.invalid", i)
		d.Recipients = append(d.Recipients, addr)
		d.Personalized = append(d.Personalized, AmandaPersonalized{Recipient: addr, Subject: fmt.Sprintf("Catalog %d", i), Body: fmt.Sprintf("Dear person %d, here is your requested catalog.", i)})
		if i%50 == 0 {
			r, err := bulkmail.SubmitManualReview(ctx, db, actor, bulkmail.ManualReviewInput{Addresses: strings.Join(d.Recipients[i-50:i], "\n"), IdempotencyKey: uuid.NewString()})
			if err != nil {
				t.Fatal(err)
			}
			d.ReviewIDs = append(d.ReviewIDs, r.ID)
		}
	}
	d.ReviewID = d.ReviewIDs[0]
	approval := func(in AmandaDraft) AmandaConfirm {
		t.Helper()
		p, err := s.preview(ctx, db, actor, in)
		if err != nil || !p.Enabled || p.ResumeOnly != in.ResumeOnly || !p.Tracking {
			t.Fatal("preview", err, p.BlockReason)
		}
		return AmandaConfirm{AmandaDraft: in, Fingerprint: p.Fingerprint, Confirmed: true}
	}
	c := approval(d)
	dispatch := func(c AmandaConfirm, i int) (AmandaReceipt, error) {
		c.Index = &i
		return s.dispatch(ctx, db, actor, c)
	}
	for i := 0; i < 10; i++ {
		r, err := dispatch(c, i)
		if err != nil || (i < 9 && r.State != "accepted") || (i == 9 && (r.State != "rejected" || r.FailureReason != "rejected")) {
			t.Fatalf("at %d: %+v %v", i, r, err)
		}
		now = now.Add(181 * time.Second)
	}
	if _, err := dispatch(c, 10); err == nil || n != 10 {
		t.Fatal("crossed generic rejection")
	}
	rest := func(i int) AmandaDraft {
		out := d
		out.Recipients = d.Recipients[i:]
		out.Personalized = d.Personalized[i:]
		out.ResumeOnly = true
		return out
	}
	for _, idx := range []int{0, 9} {
		item := rest(idx)
		item.Recipients = item.Recipients[:1]
		item.Personalized = item.Personalized[:1]
		if _, err := s.preview(ctx, db, actor, item); err == nil {
			t.Fatal("attempted position included", idx)
		}
	}
	c = approval(rest(10))
	mutated := c
	mutated.ResumeOnly = false
	if _, err := dispatch(mutated, 0); err == nil || n != 10 {
		t.Fatal("changed mode accepted")
	}
	for i := 0; i < 90; i++ {
		if i == 80 {
			if _, err := dispatch(c, i); err == nil || n != 90 {
				t.Fatal("expired approval accepted")
			}
			c = approval(rest(90))
		}
		pos := i
		if i >= 80 {
			pos -= 80
		}
		r, err := dispatch(c, pos)
		if err != nil || r.State != "accepted" || !r.Tracking {
			t.Fatalf("resume at %d: %+v %v", i, r, err)
		}
		now = now.Add(181 * time.Second)
	}
	if n != 100 || len(attempts) != 100 {
		t.Fatal("incorrect unique attempt count", n, len(attempts))
	}
	count("okwhip_outreach_deliveries WHERE state='accepted'", 99)
	count("okwhip_outreach_deliveries WHERE evidence->>'resume_only'='true'", 90)
	count("okwhip_amanda_tracking WHERE slot=-1", 100)
}

func TestAmandaResumeSkipPostgres(t *testing.T) {
	for _, scheduled := range []bool{false, true} {
		t.Run(fmt.Sprintf("scheduled=%v", scheduled), func(t *testing.T) {
			db, exec, count := amandaFixture(t)
			ctx := context.Background()
			t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
			now := time.Date(2030, 1, 7, 10, 0, 0, 0, time.UTC)
			// One invalid address reaches, but does not exceed, the health limit.
			exec(`INSERT INTO okwhip_outreach_deliveries(reference,email,company_domain,mailbox,scheduled_at,next_at,state,sent_at,evidence,actor)
			SELECT 'seed-'||n,'seed'||n||'@fixture.invalid','fixture.invalid',?,?,?,'accepted',?,'{}',7 FROM generate_series(1,50) AS n`, outreachsmtp.AmandaEmail, now.Unix()-86400, now.Unix()-86400, now.Unix()-86400)
			exec("CREATE TABLE account (account_id bigint,status int)")
			exec("CREATE TABLE role (role_id bigint,status int,role_name text)")
			exec("CREATE TABLE account_role(account_id bigint,role_id bigint)")
			exec("INSERT INTO account VALUES (7,1)")
			exec("INSERT INTO role VALUES(1,1,'admin')")
			exec("INSERT INTO account_role VALUES(7,1)")
			d := personalizedDraft()
			list, err := bulkmail.SubmitManualReview(ctx, db, 7, bulkmail.ManualReviewInput{Addresses: strings.Join(d.Recipients, "\n"), IdempotencyKey: uuid.NewString()})
			if err != nil {
				t.Fatal(err)
			}
			d.ReviewID = list.ID
			if scheduled {
				d.SendAt = now.Add(time.Hour).Unix()
			}
			calls := 0
			var last time.Time
			s := amandaService{now: func() time.Time { return now }, wait: func(_ context.Context, delay time.Duration) error { now = now.Add(delay); return nil },
				send: func(_ context.Context, m outreachsmtp.Message) error {
					if calls >= len(d.Recipients) || m.To != d.Recipients[calls] || (!last.IsZero() && now.Sub(last) < time.Minute) {
						t.Fatal("order/pacing violation")
					}
					calls++
					last = now
					if calls == 1 {
						return outreachsmtp.ErrHardBounce
					}
					return nil
				}}
			p, err := s.preview(ctx, db, 7, d)
			if err != nil || !p.Enabled {
				t.Fatal("preview", err, p.BlockReason)
			}
			if scheduled {
				_, err = s.schedule(ctx, db, 7, AmandaScheduleRequest{Action: "create", Confirmed: true, Draft: &d, Fingerprint: p.Fingerprint})
				if err != nil {
					t.Fatal(err)
				}
				now = now.Add(time.Hour)
				s.runScheduled(ctx, db, 7)
				s.runScheduled(ctx, db, 7)
				count("okwhip_amanda_schedules WHERE state='completed' AND accepted=total-1 AND reason LIKE '%跳过 1%'", 1)
			} else {
				for i := range d.Recipients {
					c := AmandaConfirm{AmandaDraft: d, Confirmed: true, Index: &i, Fingerprint: p.Fingerprint}
					if i == 1 {
						if _, err = s.dispatch(ctx, db, 7, c); err != errBatchInterval {
							t.Fatal("missing delay after invalid", err)
						}
						now = now.Add(time.Minute)
					}
					r, err := s.dispatch(ctx, db, 7, c)
					if err != nil || (i == 0 && !r.invalidAddress()) || (i > 0 && r.State != "accepted") {
						t.Fatal(i, r, err)
					}
					if i > 0 {
						now = now.Add(time.Minute)
					}
				}
			}
			if calls != len(d.Recipients) {
				t.Fatal("unexpected attempts", calls)
			}
			count("okwhip_suppressions WHERE kind='email'", 1)
			count("okwhip_outreach_deliveries WHERE evidence->>'failure_reason'='invalid_address'", 1)
		})
	}
}
