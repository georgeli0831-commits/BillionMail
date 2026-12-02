package mailprovider

// Synthetic fixtures only: an isolated local PostgreSQL schema and a local TLS
// server standing in for the provider. Nothing reaches Resend.

import (
	"billionmail-core/internal/service/outboundpolicy"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

type capture struct {
	mu     sync.Mutex
	keys   []string
	bodies []string
	status int
	reply  string
	retry  string
	daily  string
}

func ledgerFixture(t *testing.T) (gdb.DB, *capture) {
	t.Helper()
	if os.Getenv("BM1_TEST_POSTGRES") != "true" {
		t.Skip("set BM1_TEST_POSTGRES=true for the isolated local PostgreSQL fixture")
	}
	configure(t)
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "true")
	ctx := context.Background()
	port := os.Getenv("BILLIONMAIL_TEST_POSTGRES_PORT")
	if port == "" {
		port = "25439"
	}
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: port, User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("mail_https_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	node.Namespace = schema
	db, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Close(ctx)
		_, _ = admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`)
		_ = admin.Close(ctx)
	})
	for repeat := 0; repeat < 2; repeat++ {
		for _, statement := range SchemaStatements() {
			if _, err := db.Exec(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
	}
	c := &capture{status: 200}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		c.mu.Lock()
		c.keys, c.bodies = append(c.keys, r.Header.Get("Idempotency-Key")), append(c.bodies, string(raw))
		status, reply, retry, daily := c.status, c.reply, c.retry, c.daily
		c.mu.Unlock()
		if retry != "" {
			w.Header().Set("Retry-After", retry)
		}
		if daily != "" {
			w.Header().Set("X-Resend-Daily-Quota", daily)
		}
		w.WriteHeader(status)
		if status == 200 {
			_, _ = w.Write([]byte(`{"id":"synthetic-email-id"}`))
		} else {
			_, _ = w.Write([]byte(reply))
		}
	}))
	t.Cleanup(server.Close)
	oldEndpoint, oldClient, oldDB, oldNow := endpoint, newHTTPClient, ledgerDB, ledgerNow
	endpoint, ledgerDB = server.URL+"/emails", func() gdb.DB { return db }
	newHTTPClient = func() (*http.Client, error) { return server.Client(), nil }
	t.Cleanup(func() { endpoint, newHTTPClient, ledgerDB, ledgerNow = oldEndpoint, oldClient, oldDB, oldNow })
	return db, c
}

func campaignMail(messageID, body string) Mail {
	m := good()
	m.IdempotencyKey = ""
	m.DispatchKey, m.MessageID = "campaign:7:42", messageID
	m.HTML = body
	return m
}

func TestLedgerRecoveryReusesMessageIDKeyAndExactBytes(t *testing.T) {
	db, c := ledgerFixture(t)
	ctx := context.Background()
	first, err := ReserveMessageID(ctx, db, "campaign:7:42", func() string { return "<1.first@example.com>" })
	if err != nil {
		t.Fatal(err)
	}
	again, _ := ReserveMessageID(ctx, db, "campaign:7:42", func() string { return "<2.second@example.com>" })
	if first != "<1.first@example.com>" || again != first {
		t.Fatalf("recovery must keep the reserved Message-ID: %q %q", first, again)
	}
	if _, err := Deliver(ctx, campaignMail(first, "<p>first build</p>")); err != nil {
		t.Fatal(err)
	}
	// Crash after the provider accepted but before anything was recorded.
	if _, err := db.Exec(ctx, `UPDATE okwhip_mail_https_dispatch SET state='sending' WHERE dispatch_key='campaign:7:42'`); err != nil {
		t.Fatal(err)
	}
	// The recovered build differs (fresh one-click/tracking) but must not be sent.
	if _, err := Deliver(ctx, campaignMail(first, "<p>rebuilt after crash</p>")); err != nil {
		t.Fatal(err)
	}
	if len(c.keys) != 2 || c.keys[0] != c.keys[1] || c.bodies[0] != c.bodies[1] {
		t.Fatalf("recovery changed the provider request: keys=%v same-body=%v", c.keys, len(c.bodies) == 2 && c.bodies[0] == c.bodies[1])
	}
	// Once acceptance is recorded, another recovery sends nothing.
	result, err := Deliver(ctx, campaignMail(first, "<p>third build</p>"))
	if err != nil || !result.Replayed || result.ID != "synthetic-email-id" || len(c.keys) != 2 {
		t.Fatalf("recorded acceptance re-sent: %+v %v calls=%d", result, err, len(c.keys))
	}
	if _, err := Deliver(ctx, campaignMail("<3.other@example.com>", "<p>x</p>")); !errors.Is(err, ErrMessage) {
		t.Fatalf("a message built with another Message-ID must be refused: %v", err)
	}
}

func TestLedgerUnknownBeyondWindowNeedsReviewAndRejectedMayRetry(t *testing.T) {
	db, c := ledgerFixture(t)
	ctx := context.Background()
	id, _ := ReserveMessageID(ctx, db, "campaign:7:42", func() string { return "<1.first@example.com>" })
	c.status = 502
	if _, err := Deliver(ctx, campaignMail(id, "<p>a</p>")); !errors.Is(err, ErrUncertain) {
		t.Fatalf("5xx: %v", err)
	}
	ledgerNow = func() time.Time { return time.Now().Add(replayWindow + time.Minute) }
	c.status = 200
	if _, err := Deliver(ctx, campaignMail(id, "<p>a</p>")); !errors.Is(err, ErrNeedsReview) || len(c.keys) != 1 {
		t.Fatalf("unknown beyond the dedupe window was re-sent: %v calls=%d", err, len(c.keys))
	}
	ledgerNow = time.Now
	// A definite rejection was never sent: a later attempt is fresh.
	if _, err := db.Exec(ctx, `UPDATE okwhip_mail_https_dispatch SET state='reserved'`); err != nil {
		t.Fatal(err)
	}
	c.status = 422
	if _, err := Deliver(ctx, campaignMail(id, "<p>bad</p>")); !errors.Is(err, ErrRejected) {
		t.Fatalf("422: %v", err)
	}
	c.status = 200
	if _, err := Deliver(ctx, campaignMail(id, "<p>fixed</p>")); err != nil {
		t.Fatal(err)
	}
	if c.keys[len(c.keys)-1] == c.keys[len(c.keys)-2] {
		t.Fatal("a fresh attempt after a definite rejection must use a new key")
	}
}

func ledgerRow(t *testing.T, db gdb.DB) (string, int, string, string) {
	t.Helper()
	row, err := db.GetOne(context.Background(), `SELECT state,attempt,idempotency_key,provider_id FROM okwhip_mail_https_dispatch WHERE dispatch_key='campaign:7:42'`)
	if err != nil {
		t.Fatal(err)
	}
	return row["state"].String(), row["attempt"].Int(), row["idempotency_key"].String(), row["provider_id"].String()
}

func TestLedgerRefusesIdentityDriftWithoutTouchingTheUncertainAttempt(t *testing.T) {
	db, c := ledgerFixture(t)
	ctx := context.Background()
	id, _ := ReserveMessageID(ctx, db, "campaign:7:42", func() string { return "<1.first@example.com>" })
	c.status = 502
	if _, err := Deliver(ctx, campaignMail(id, "<p>a</p>")); !errors.Is(err, ErrUncertain) {
		t.Fatal(err)
	}
	state, attempt, key, _ := ledgerRow(t, db)
	c.status = 200
	other := campaignMail(id, "<p>a</p>")
	other.To = []string{"someone-else@example.org"}
	if _, err := Deliver(ctx, other); !errors.Is(err, ErrIdentityDrift) {
		t.Fatalf("new recipient: %v", err)
	}
	// The owner moves to another allowed domain and drops the old one.
	if _, err := SaveSettings(SettingsInput{Enabled: true, Domains: []string{"example.net"}}); err != nil {
		t.Fatal(err)
	}
	moved := campaignMail(id, "<p>a</p>")
	moved.From = "Sales <sales@example.net>"
	if _, err := Deliver(ctx, moved); !errors.Is(err, ErrIdentityDrift) {
		t.Fatalf("new sender: %v", err)
	}
	if _, err := Deliver(ctx, campaignMail(id, "<p>a</p>")); !errors.Is(err, ErrSender) {
		t.Fatalf("removed sender domain must not be replayed: %v", err)
	}
	if len(c.keys) != 1 {
		t.Fatalf("drifted replay reached the provider: %d", len(c.keys))
	}
	if s2, a2, k2, _ := ledgerRow(t, db); s2 != state || a2 != attempt || k2 != key {
		t.Fatalf("uncertain attempt changed: %s/%d -> %s/%d", state, attempt, s2, a2)
	}
}

func TestLedgerBlockedReplayKeepsUncertaintyAndKey(t *testing.T) {
	db, c := ledgerFixture(t)
	ctx := context.Background()
	id, _ := ReserveMessageID(ctx, db, "campaign:7:42", func() string { return "<1.first@example.com>" })
	c.status = 502
	_, _ = Deliver(ctx, campaignMail(id, "<p>a</p>"))
	_, attempt, key, _ := ledgerRow(t, db)
	// The delivery gate closes between the ledger decision and the request.
	newHTTPClient = func() (*http.Client, error) {
		t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
		return &http.Client{}, nil
	}
	if _, err := Deliver(ctx, campaignMail(id, "<p>a</p>")); !outboundpolicy.IsDisabled(err) {
		t.Fatalf("blocked replay: %v", err)
	}
	if state, a2, k2, _ := ledgerRow(t, db); state != "unknown" || a2 != attempt || k2 != key {
		t.Fatalf("blocked replay rewrote the attempt: %s/%d", state, a2)
	}
}

func TestLedgerConcurrentAcceptanceWinsAndOldAttemptsCannotOverwrite(t *testing.T) {
	db, _ := ledgerFixture(t)
	ctx := context.Background()
	id, _ := ReserveMessageID(ctx, db, "campaign:7:42", func() string { return "<1.first@example.com>" })
	if _, err := db.Exec(ctx, `UPDATE okwhip_mail_https_dispatch SET state='sending',attempt=1,idempotency_key='dk-a',payload='{}',first_attempt_at=? WHERE dispatch_key='campaign:7:42'`, time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	_ = id
	// A finishes unknown, then B (same attempt and key) is accepted.
	if err := finish(db, "campaign:7:42", 1, "dk-a", "unknown", "", "http_502"); err != nil {
		t.Fatal(err)
	}
	if err := finish(db, "campaign:7:42", 1, "dk-a", "accepted", "synthetic-email-id", ""); err != nil {
		t.Fatal(err)
	}
	if state, _, _, provider := ledgerRow(t, db); state != "accepted" || provider != "synthetic-email-id" {
		t.Fatalf("acceptance lost: %s %s", state, provider)
	}
	// Late errors never overwrite acceptance.
	for _, outcome := range []string{"unknown", "rejected"} {
		_ = finish(db, "campaign:7:42", 1, "dk-a", outcome, "", "late")
	}
	if state, _, _, _ := ledgerRow(t, db); state != "accepted" {
		t.Fatalf("late error overwrote acceptance: %s", state)
	}
	// A result for an older attempt matches nothing.
	if _, err := db.Exec(ctx, `UPDATE okwhip_mail_https_dispatch SET state='sending',attempt=2,idempotency_key='dk-b',provider_id=''`); err != nil {
		t.Fatal(err)
	}
	_ = finish(db, "campaign:7:42", 1, "dk-a", "accepted", "old-id", "")
	if state, attempt, _, provider := ledgerRow(t, db); state != "sending" || attempt != 2 || provider != "" {
		t.Fatalf("old attempt overwrote the newer one: %s %d %s", state, attempt, provider)
	}
}

func TestLedgerAcceptedDispatchCannotConfirmChangedIdentity(t *testing.T) {
	db, c := ledgerFixture(t)
	ctx := context.Background()
	id, _ := ReserveMessageID(ctx, db, "campaign:7:42", func() string { return "<1.first@example.com>" })
	if _, err := Deliver(ctx, campaignMail(id, "<p>a</p>")); err != nil {
		t.Fatal(err)
	}
	changed := campaignMail(id, "<p>a</p>")
	changed.From, changed.To = "Billing <billing@example.com>", []string{"another@example.net"}
	if result, err := Deliver(ctx, changed); !errors.Is(err, ErrIdentityDrift) || result.Replayed || result.ID != "" {
		t.Fatalf("accepted row confirmed a changed identity: %+v %v", result, err)
	}
	if result, err := Deliver(ctx, campaignMail(id, "<p>rebuilt</p>")); err != nil || !result.Replayed || len(c.keys) != 1 {
		t.Fatalf("same identity must still replay acceptance: %+v %v calls=%d", result, err, len(c.keys))
	}
}

func TestLedgerAcceptanceOutranksConcurrentRejectionForTheSameAttempt(t *testing.T) {
	db, _ := ledgerFixture(t)
	ctx := context.Background()
	if _, err := ReserveMessageID(ctx, db, "campaign:7:42", func() string { return "<1.second@example.com>" }); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE okwhip_mail_https_dispatch SET state='sending',attempt=1,idempotency_key='dk-a',payload='{}',first_attempt_at=? WHERE dispatch_key='campaign:7:42'`, time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	// A finishes 429/rejected first, then B (same attempt and key) gets 200+id.
	if err := finish(db, "campaign:7:42", 1, "dk-a", "rejected", "", "http_429"); err != nil {
		t.Fatal(err)
	}
	if err := finish(db, "campaign:7:42", 1, "dk-a", "accepted", "synthetic-email-id", ""); err != nil {
		t.Fatal(err)
	}
	if state, attempt, key, provider := ledgerRow(t, db); state != "accepted" || attempt != 1 || key != "dk-a" || provider != "synthetic-email-id" {
		t.Fatalf("explicit acceptance dropped after rejection: %s %d %s %s", state, attempt, key, provider)
	}
	_ = finish(db, "campaign:7:42", 1, "dk-a", "rejected", "", "late")
	if state, _, _, _ := ledgerRow(t, db); state != "accepted" {
		t.Fatalf("late rejection overwrote acceptance: %s", state)
	}
	// A stale acceptance for an older attempt cannot promote a newer rejected attempt.
	if _, err := db.Exec(ctx, `UPDATE okwhip_mail_https_dispatch SET state='rejected',attempt=2,idempotency_key='dk-b',provider_id='' WHERE dispatch_key='campaign:7:42'`); err != nil {
		t.Fatal(err)
	}
	_ = finish(db, "campaign:7:42", 1, "dk-a", "accepted", "old-id", "")
	if state, attempt, _, provider := ledgerRow(t, db); state != "rejected" || attempt != 2 || provider != "" {
		t.Fatalf("old attempt promoted the newer one: %s %d %s", state, attempt, provider)
	}
}

// The owner switch is re-read right before the HTTP request: turned off after
// loadConfig, an unknown dispatch is not re-posted and keeps attempt and key.
func TestLedgerOwnerSwitchOffBeforeRequestKeepsUnknownAttempt(t *testing.T) {
	db, c := ledgerFixture(t)
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	t.Setenv(outboundpolicy.EnvHTTPSPermitted, "true")
	ctx := context.Background()
	id, _ := ReserveMessageID(ctx, db, "campaign:7:42", func() string { return "<1.first@example.com>" })
	c.status = 502
	_, _ = Deliver(ctx, campaignMail(id, "<p>a</p>"))
	state, attempt, key, _ := ledgerRow(t, db)
	calls := len(c.keys)
	if state != "unknown" || calls != 1 {
		t.Fatalf("setup: %s calls=%d", state, calls)
	}
	real := newHTTPClient
	newHTTPClient = func() (*http.Client, error) {
		if _, err := SaveSettings(SettingsInput{Enabled: false, Domains: []string{"example.com"}}); err != nil {
			t.Fatal(err)
		}
		return real()
	}
	t.Cleanup(func() { newHTTPClient = real })
	if _, err := Deliver(ctx, campaignMail(id, "<p>a</p>")); !outboundpolicy.IsDisabled(err) {
		t.Fatalf("owner off must stop as not started: %v", err)
	}
	if len(c.keys) != calls {
		t.Fatal("owner off must not POST")
	}
	if s2, a2, k2, _ := ledgerRow(t, db); s2 != "unknown" || a2 != attempt || k2 != key {
		t.Fatalf("ledger changed: %s/%d", s2, a2)
	}
}
