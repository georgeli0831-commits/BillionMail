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
}

func ledgerFixture(t *testing.T) (gdb.DB, *capture) {
	t.Helper()
	if os.Getenv("BM1_TEST_POSTGRES") != "true" {
		t.Skip("set BM1_TEST_POSTGRES=true for the isolated local PostgreSQL fixture")
	}
	configure(t)
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "true")
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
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
		status := c.status
		c.mu.Unlock()
		w.WriteHeader(status)
		if status == 200 {
			_, _ = w.Write([]byte(`{"id":"synthetic-email-id"}`))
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
