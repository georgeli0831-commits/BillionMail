package console

import (
	"context"
	"math"
	"time"

	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/mailhealth"
)

// Keep a closed projection even when the dashboard gains new fields.
type MailHealthRow struct {
	Line             string   `json:"line"`
	Mailbox          string   `json:"mailbox"`
	SentToday        int      `json:"sent_today"`
	DailyLimit       int      `json:"daily_limit"`
	Sent7d           int      `json:"sent_7d"`
	Bounce7d         int      `json:"bounce_7d"`
	Unsubscribe7d    int      `json:"unsubscribe_7d"`
	Replies7d        int      `json:"replies_7d"`
	BouncePct7d      *float64 `json:"bounce_pct_7d"`
	UnsubscribePct7d *float64 `json:"unsubscribe_pct_7d"`
	Paused           string   `json:"paused"`
}

type MailHealthReport struct {
	Rows          []MailHealthRow `json:"rows"`
	FeedbackReady bool            `json:"feedback_ready"`
}

func mailPercent(count, sent int) *float64 {
	if sent <= 0 {
		return nil
	}
	pct := math.Round(10000*float64(count)/float64(sent)) / 100
	return &pct
}

// MailHealthSummary accepts no filter or recipient identifier. Recheck the
// live scope at the data boundary, as the catalog is not an access grant.
func (s *Service) MailHealthSummary(ctx context.Context, p authz.Principal) (MailHealthReport, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := s.authorize(ctx, p, authz.MailHealthSummary); err != nil {
		return MailHealthReport{}, err
	}
	report, err := mailhealth.Summary(ctx, s.DB)
	if err != nil {
		return MailHealthReport{}, err
	}
	result := MailHealthReport{Rows: make([]MailHealthRow, 0, len(report.Rows)), FeedbackReady: report.FeedbackReady}
	for _, r := range report.Rows {
		result.Rows = append(result.Rows, MailHealthRow{
			Line: r.Line, Mailbox: r.Mailbox, SentToday: r.SentToday, DailyLimit: r.DailyLimit,
			Sent7d: r.Sent7d, Bounce7d: r.Bounce7d, Unsubscribe7d: r.Unsubscribe7d,
			Replies7d: r.Replies7d, Paused: r.Paused,
			BouncePct7d:      mailPercent(r.Bounce7d, r.Sent7d),
			UnsubscribePct7d: mailPercent(r.Unsubscribe7d, r.Sent7d),
		})
	}
	return result, nil
}
