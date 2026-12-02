package mailprovider

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestResponseLimitRequiresKnown429Classification(t *testing.T) {
	now := time.Date(2026, 12, 3, 23, 58, 0, 500000000, time.UTC)
	for _, tt := range []struct {
		name   string
		body   string
		retry  string
		reset  string
		kind   string
		expect time.Time
	}{
		{"rate", `{"name":"rate_limit_exceeded"}`, "30", "12", apiRateLimit, now.Add(30500 * time.Millisecond)},
		{"reset fallback", `{"name":"rate_limit_exceeded"}`, "", "12", apiRateLimit, now.Add(12500 * time.Millisecond)},
		{"daily UTC", `{"name":"daily_quota_exceeded"}`, "1", "", dailyLimit, time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)},
		{"monthly UTC", `{"name":"monthly_quota_exceeded"}`, "", "", monthlyLimit, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)},
		{"broker capacity", `{"error":{"type":"local_broker","message":"LOCAL_CONCURRENCY_LIMIT"}}`, "", "", brokerLimit, now.Add(5500 * time.Millisecond)},
		{"idempotency overlap", `{"name":"concurrent_idempotent_requests"}`, "5", "", "", time.Time{}},
		{"unknown gateway", `{"error":{"type":"local_broker","message":"PROVIDER_HTTP_429"}}`, "", "", "", time.Time{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			header := make(http.Header)
			header.Set("Retry-After", tt.retry)
			header.Set("Ratelimit-Reset", tt.reset)
			limit := responseLimit(header, []byte(tt.body), now)
			if tt.kind == "" {
				if limit != nil {
					t.Fatal("unrecognized refusal treated as a definitive limit")
				}
				return
			}
			if limit == nil || limit.Kind != tt.kind || !limit.RetryAt.Equal(tt.expect) {
				t.Fatalf("got %#v, expected %s at %s", limit, tt.kind, tt.expect)
			}
		})
	}
}

func TestCampaignCooldownPreservesExactAttemptAndBlocksOtherCampaigns(t *testing.T) {
	db, c := ledgerFixture(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 3, 15, 0, 0, 0, time.UTC)
	ledgerNow = func() time.Time { return now }
	id, err := ReserveMessageID(ctx, db, "campaign:7:42", func() string { return "<first@example.com>" })
	if err != nil {
		t.Fatal(err)
	}
	c.status, c.reply, c.retry = 429, `{"name":"rate_limit_exceeded","message":"synthetic"}`, "21"
	if _, err := Deliver(ctx, campaignMail(id, "<p>first</p>")); !IsLimit(err) {
		t.Fatalf("known limit was lost: %v", err)
	}
	if state, attempt, _, _ := ledgerRow(t, db); state != "rejected" || attempt != 1 {
		t.Fatalf("definitively refused attempt got %s/%d", state, attempt)
	}
	second := campaignMail("<second@example.com>", "<p>unstarted</p>")
	second.DispatchKey = "campaign:9:10"
	if _, err := Deliver(ctx, second); !IsLimit(err) || len(c.keys) != 1 {
		t.Fatalf("shared cooldown let another request through: %v calls=%d", err, len(c.keys))
	}
	now = now.Add(21 * time.Second)
	c.status = 200
	if _, err := Deliver(ctx, campaignMail(id, "<p>contents rebuilt</p>")); err != nil {
		t.Fatal(err)
	}
	if len(c.keys) != 2 || c.keys[0] != c.keys[1] || c.bodies[0] != c.bodies[1] {
		t.Fatal("resuming changed the stored provider attempt")
	}
}

func TestCampaignQuotaCannotDowngradeAnUncertainReplay(t *testing.T) {
	db, c := ledgerFixture(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 15, 0, 0, 0, time.UTC)
	ledgerNow = func() time.Time { return now }
	id, _ := ReserveMessageID(ctx, db, "campaign:7:42", func() string { return "<first@example.com>" })
	c.status = 409
	if _, err := Deliver(ctx, campaignMail(id, "<p>first</p>")); !errors.Is(err, ErrUncertain) {
		t.Fatalf("idempotency overlap was downgraded: %v", err)
	}
	c.status, c.reply = 429, `{"name":"monthly_quota_exceeded"}`
	if _, err := Deliver(ctx, campaignMail(id, "<p>retry</p>")); !IsLimit(err) {
		t.Fatalf("known quota was lost: %v", err)
	}
	if state, attempt, _, _ := ledgerRow(t, db); state != "unknown" || attempt != 1 {
		t.Fatalf("uncertain attempt was downgraded: %s/%d", state, attempt)
	}
	now = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := Deliver(ctx, campaignMail(id, "<p>retry</p>")); !errors.Is(err, ErrNeedsReview) || len(c.keys) != 2 {
		t.Fatalf("expired uncertainty sent again: %v calls=%d", err, len(c.keys))
	}
}

func TestDailyQuotaPausesManagedTasksUntilExplicitResume(t *testing.T) {
	db, c := ledgerFixture(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 3, 23, 55, 0, 0, time.UTC)
	ledgerNow = func() time.Time { return now }
	for _, statement := range []string{
		`CREATE TABLE email_tasks (id INT PRIMARY KEY,pause INT,task_process INT)`,
		`CREATE TABLE okwhip_bulk_campaigns (task_id INT PRIMARY KEY)`,
		`INSERT INTO email_tasks VALUES (7,0,1),(8,0,0),(9,0,0),(10,0,2)`,
		`INSERT INTO okwhip_bulk_campaigns VALUES (7),(9),(10)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	id, _ := ReserveMessageID(ctx, db, "campaign:7:42", func() string { return "<first@example.com>" })
	c.status, c.reply = 429, `{"name":"daily_quota_exceeded"}`
	if _, err := Deliver(ctx, campaignMail(id, "<p>first</p>")); !IsLimit(err) {
		t.Fatalf("expected daily quota, got %v", err)
	}
	now = now.Add(5 * time.Minute)
	if err := CampaignLimit(ctx, db); err != nil {
		t.Fatalf("quota reset did not clear the timed gate: %v", err)
	}
	paused, err := db.GetAll(ctx, "SELECT id FROM email_tasks WHERE pause=1 AND task_process=3 ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	if len(paused) != 2 || paused[0]["id"].Int() != 7 || paused[1]["id"].Int() != 9 {
		t.Fatalf("quota paused wrong tasks: %v", paused)
	}
}

func TestFreshAttemptAfterDefiniteMonthlyRefusalKeepsFrozenMail(t *testing.T) {
	db, c := ledgerFixture(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	ledgerNow = func() time.Time { return now }
	id, _ := ReserveMessageID(ctx, db, "campaign:7:42", func() string { return "<first@example.com>" })
	c.status, c.reply = 429, `{"name":"monthly_quota_exceeded"}`
	if _, err := Deliver(ctx, campaignMail(id, "<p>original</p>")); !IsLimit(err) {
		t.Fatalf("known quota was lost: %v", err)
	}
	now = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	c.status = 200
	if _, err := Deliver(ctx, campaignMail(id, "<p>changed</p>")); err != nil {
		t.Fatal(err)
	}
	if len(c.keys) != 2 || c.keys[0] == c.keys[1] || c.bodies[0] != c.bodies[1] {
		t.Fatal("an expired but definitely refused attempt should use fresh key and the exact frozen request")
	}
}
