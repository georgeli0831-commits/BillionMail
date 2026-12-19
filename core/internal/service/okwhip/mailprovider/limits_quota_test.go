package mailprovider

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func TestInvalidQuotaHeadersDoNotInventUsage(t *testing.T) {
	for _, values := range [][]string{nil, {""}, {"-1"}, {"0, 99"}, {"4e2"}, {" 50"}, {"0000000001"}, {"49", "50"}} {
		headers := http.Header{"X-Resend-Daily-Quota": values}
		if err := ObserveCampaignQuota(context.Background(), nil, headers); err != nil {
			t.Fatalf("malformed header unexpectedly triggered a write: %q: %v", values, err)
		}
	}
	for _, raw := range []string{"0", "50", "2800"} {
		headers := http.Header{"X-Resend-Monthly-Quota": []string{raw}}
		if err := ObserveCampaignQuota(context.Background(), nil, headers); !errors.Is(err, ErrStorage) {
			t.Fatalf("valid header %q was ignored: %v", raw, err)
		}
	}
}

func TestCampaignQuotaObservationsReserveRoomUntilUTCReset(t *testing.T) {
	db, _ := ledgerFixture(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 3, 23, 55, 0, 0, time.UTC)
	ledgerNow = func() time.Time { return now }
	observe := func(daily, monthly string) {
		t.Helper()
		headers := http.Header{}
		if daily != "" {
			headers.Set("X-Resend-Daily-Quota", daily)
		}
		if monthly != "" {
			headers.Set("X-Resend-Monthly-Quota", monthly)
		}
		if err := ObserveCampaignQuota(ctx, db, headers); err != nil {
			t.Fatal(err)
		}
	}
	requireHold := func(kind string, retry time.Time) {
		t.Helper()
		var limit *LimitError
		err := CampaignLimit(ctx, db)
		if !errors.As(err, &limit) || limit.Kind != kind || !limit.RetryAt.Equal(retry) {
			t.Fatalf("want %s %s, got %#v %v", kind, retry, limit, err)
		}
	}
	observe("49", "2799")
	if err := CampaignLimit(ctx, db); err != nil {
		t.Fatalf("usage below reserve threshold: %v", err)
	}
	observe("50", "")
	observe("30", "")
	requireHold("daily_quota_reserved", time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC))
	if err := CampaignProviderCooldown(ctx, db); err != nil {
		t.Fatalf("soft reserve must not affect generic HTTPS campaigns: %v", err)
	}
	now = now.Add(5 * time.Minute)
	if err := CampaignLimit(ctx, db); err != nil {
		t.Fatalf("daily soft gate did not reset: %v", err)
	}
	observe("", "2800")
	requireHold("monthly_quota_reserved", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	now = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := CampaignLimit(ctx, db); err != nil {
		t.Fatalf("monthly soft gate did not reset: %v", err)
	}
	observe("", "2802")
	now = now.Add(-time.Hour)
	observe("", "50")
	now = now.Add(time.Hour)
	requireHold("monthly_quota_reserved", time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC))
}

func TestProviderResponseProtectsQuotaForManagedDispatchOnly(t *testing.T) {
	_, captured := ledgerFixture(t)
	ctx := context.Background()
	ledgerNow = func() time.Time { return time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC) }
	captured.daily = "50"
	if _, err := Deliver(ctx, good()); err != nil {
		t.Fatal(err)
	}
	message := campaignMail("<synthetic@example.com>", "<p>fixture</p>")
	message.BeforeDispatch = func(ctx context.Context, tx gdb.TX) error {
		return CheckCampaignLimitTx(ctx, tx)
	}
	if _, err := Deliver(ctx, message); !IsLimit(err) || len(captured.keys) != 1 {
		t.Fatalf("managed send did not stop at observed shared reserve: %v calls=%d", err, len(captured.keys))
	}
	message.BeforeDispatch = nil
	if _, err := Deliver(ctx, message); err != nil || len(captured.keys) != 2 {
		t.Fatalf("generic campaign was unexpectedly stopped by managed reserve: %v calls=%d", err, len(captured.keys))
	}
}
