package outreach

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"github.com/google/uuid"
)

func TestAmandaFailureReasonRedaction(t *testing.T) {
	if failureReason(nil) != "" || failureReason(errors.New("ESO_LOCAL_SPAM ok-secret")) != "unknown" {
		t.Fatal("untyped errors must not become provider evidence")
	}
	for _, state := range []string{"accepted", "sending", "unknown", "rejected"} {
		if storedFailure(state, "ok-secret") != "" || storedFailure(state, "") != "" {
			t.Fatalf("unsafe or missing historical evidence on %s", state)
		}
	}
	if storedFailure("accepted", "invalid_address") != "" || storedFailure("unknown", "invalid_address") != "" {
		t.Fatal("inconsistent receipt would incorrectly allow continuation")
	}
}

func TestAmandaFailurePostgres(t *testing.T) {
	for _, tc := range []struct {
		err               error
		want, state, kind string
		pause             bool
	}{
		{outreachsmtp.ErrTransport, "transport", "rejected", "", false},
		{outreachsmtp.ErrAuth, "auth_failed", "rejected", "auth_failed", false},
		{outreachsmtp.ErrRejected, "rejected", "rejected", "", false},
		{outreachsmtp.ErrRecipientRejected, "recipient_rejected", "rejected", "", false},
		{outreachsmtp.ErrDisabled, "configuration", "rejected", "", false},
		{outreachsmtp.ErrUnknown, "unknown", "unknown", "", false},
		{outreachsmtp.ErrHardBounce, "invalid_address", "rejected", "hard_bounce", false},
		{outreachsmtp.ErrAliFrequency, "ali_frequency", "rejected", "policy_rejection", true},
		{outreachsmtp.ErrAliSpam, "ali_spam", "rejected", "policy_rejection", true},
	} {
		t.Run(tc.want, func(t *testing.T) {
			db, exec, count := amandaFixture(t)
			ctx := context.Background()
			const actor int64 = 7
			t.Setenv(outreachsmtp.AmandaEnabledEnv, "true")
			d := personalizedDraft()
			d.Tracking = true
			d.Design = reviewedDesign()
			review, err := bulkmail.SubmitManualReview(ctx, db, actor, bulkmail.ManualReviewInput{Addresses: strings.Join(d.Recipients, "\n"), IdempotencyKey: uuid.NewString()})
			if err != nil {
				t.Fatal(err)
			}
			d.ReviewID = review.ID
			calls := 0
			s := amandaService{
				now: func() time.Time { return time.Date(2030, 1, 7, 12, 0, 0, 0, time.UTC) },
				send: func(context.Context, outreachsmtp.Message) error {
					calls++
					return fmt.Errorf("private-diagnostic: %w", tc.err)
				},
			}
			p, err := s.preview(ctx, db, actor, d)
			if err != nil || !p.Enabled {
				t.Fatal("fixture preview", err, p.BlockReason)
			}
			i := 0
			c := AmandaConfirm{AmandaDraft: d, Confirmed: true, Index: &i, Fingerprint: p.Fingerprint}
			r, err := s.dispatch(ctx, db, actor, c)
			if err != nil || r.State != tc.state || r.FailureReason != tc.want || !r.Tracking || calls != 1 {
				t.Fatal("incorrect immediate result", r.State, r.FailureReason, err)
			}
			count("okwhip_outreach_deliveries WHERE evidence::text LIKE '%private-diagnostic%'", 0)
			load := func() AmandaReceipt {
				t.Helper()
				st, err := s.status(ctx, db, actor, d.lookup())
				if err != nil || len(st.Receipts) != 1 || st.BatchPaused != tc.pause || tc.pause && st.Enabled {
					t.Fatal("wrong pause or receipt count", err, st.BatchPaused, len(st.Receipts))
				}
				return st.Receipts[0]
			}
			row := load()
			if row.State != r.State || row.Reference != r.Reference || row.FailureReason != tc.want || !row.Tracking || row.Channel != "" {
				t.Fatal("readback lost diagnostics", row.State, row.FailureReason)
			}
			if tc.kind != "" {
				count("okwhip_mail_feedback WHERE kind='"+tc.kind+"'", 1)
			} else {
				count("okwhip_mail_feedback", 0)
			}
			if tc.kind == "hard_bounce" {
				count("okwhip_suppressions WHERE kind='email' AND source='mail_hard_bounce'", 1)
			} else {
				count("okwhip_suppressions", 0)
			}
			// Simulate an old receipt, then an installation without old tokens.
			exec("UPDATE okwhip_outreach_deliveries SET evidence=(evidence-'failure_reason'-'tracking')||'{\"channel\":\"directmail\"}'::jsonb")
			if old := load(); old.FailureReason != "" || !old.Tracking || old.Channel != directMail {
				t.Fatal("legacy receipt lost channel or tracking, or acquired a fabricated reason")
			}
			exec("DROP TABLE okwhip_amanda_tracking")
			if load().Tracking {
				t.Fatal("missing tracking proof inferred as true")
			}
			count("okwhip_outreach_deliveries WHERE jsonb_exists(evidence,'failure_reason') OR jsonb_exists(evidence,'tracking')", 0)
		})
	}
}
