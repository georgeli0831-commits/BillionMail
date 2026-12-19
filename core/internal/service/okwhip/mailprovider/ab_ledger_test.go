package mailprovider

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func TestABCampaignDoesNotRetryDefinitiveRefusals(t *testing.T) {
	for _, status := range []int{http.StatusUnprocessableEntity, http.StatusTooManyRequests} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			db, provider := ledgerFixture(t)
			ctx := context.Background()
			now := time.Date(2026, 12, 3, 15, 0, 0, 0, time.UTC)
			ledgerNow = func() time.Time { return now }
			id, err := ReserveMessageID(ctx, db, "campaign:7:42", func() string { return "<inbox-ab@example.com>" })
			if err != nil {
				t.Fatal(err)
			}
			m := campaignMail(id, "<p>synthetic A/B</p>")
			m.BeforeDispatch = func(context.Context, gdb.TX) error { return nil }
			m.NoRetryAfterRejection = true
			provider.mu.Lock()
			provider.status, provider.reply = status, `{"name":"rate_limit_exceeded"}`
			provider.mu.Unlock()
			if _, err := Deliver(ctx, m); !errors.Is(err, ErrRejected) && !IsLimit(err) {
				t.Fatalf("unexpected refusal: %v", err)
			}
			now = now.Add(time.Minute)
			provider.mu.Lock()
			provider.status = http.StatusOK
			provider.mu.Unlock()
			if _, err := Deliver(ctx, m); !errors.Is(err, ErrRejected) {
				t.Fatalf("definitive refusal did not stay terminal: %v", err)
			}
			state, attempt, _, _ := ledgerRow(t, db)
			provider.mu.Lock()
			calls := len(provider.keys)
			provider.mu.Unlock()
			if calls != 1 || state != "rejected" || attempt != 1 {
				t.Fatalf("expected one rejected attempt: calls=%d %s/%d", calls, state, attempt)
			}
		})
	}
}
