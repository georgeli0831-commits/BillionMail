package sso

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// countingJWKS is a pure in-memory RoundTripper: no network at all.
type countingJWKS struct {
	calls atomic.Int32
	fail  atomic.Bool
	delay time.Duration
	key   *rsa.PrivateKey
	kid   string
}

func (c *countingJWKS) RoundTrip(r *http.Request) (*http.Response, error) {
	c.calls.Add(1)
	time.Sleep(c.delay)
	if c.fail.Load() {
		return nil, errors.New("synthetic outage")
	}
	body, _ := json.Marshal(map[string]any{"keys": []map[string]string{{"kty": "RSA", "kid": c.kid, "alg": "RS256",
		"n": base64.RawURLEncoding.EncodeToString(c.key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(c.key.E)).Bytes())}}})
	rec := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Request: r}
	rec.Body = io.NopCloser(bytes.NewReader(body))
	return rec, nil
}

func jwksFixture(t *testing.T) (*countingJWKS, func(d time.Duration)) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	rt := &countingJWKS{key: key, kid: "k1", delay: 20 * time.Millisecond}
	oldClient, oldNow := newHTTPClient, now
	base := time.Now()
	var offset atomic.Int64
	now = func() time.Time { return base.Add(time.Duration(offset.Load())) }
	newHTTPClient = func() (*http.Client, error) { return &http.Client{Transport: rt}, nil }
	resetJWKSCache()
	t.Cleanup(func() { newHTTPClient, now = oldClient, oldNow; resetJWKSCache() })
	return rt, func(d time.Duration) { offset.Add(int64(d)) }
}

const fixedJWKS = "https://jwks.fixture.invalid/certs"

func TestJWKSConcurrentUnknownKidIsOneRequest(t *testing.T) {
	rt, _ := jwksFixture(t)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = publicKey(context.Background(), fixedJWKS, "unknown-kid")
		}()
	}
	wg.Wait()
	if got := rt.calls.Load(); got != 1 {
		t.Fatalf("12 concurrent unknown-kid lookups made %d requests, want 1", got)
	}
}

func TestJWKSFailuresStartCooldownAndCachedKeyStaysUsable(t *testing.T) {
	rt, advance := jwksFixture(t)
	ctx := context.Background()
	if _, err := publicKey(ctx, fixedJWKS, "k1"); err != nil || rt.calls.Load() != 1 {
		t.Fatal("initial fetch failed", err)
	}
	advance(11 * time.Minute) // cached key now stale
	rt.fail.Store(true)
	for i := 0; i < 5; i++ {
		key, err := publicKey(ctx, fixedJWKS, "k1")
		if err != nil || key == nil {
			t.Fatal("cached key unusable during provider outage", err)
		}
		if _, err = publicKey(ctx, fixedJWKS, "other-kid"); err == nil {
			t.Fatal("unknown kid accepted")
		}
	}
	if got := rt.calls.Load(); got != 2 {
		t.Fatalf("5 rounds during an outage made %d total requests, want 2", got)
	}
	advance(61 * time.Second)
	rt.fail.Store(false)
	if _, err := publicKey(ctx, fixedJWKS, "k1"); err != nil {
		t.Fatal(err)
	}
	if got := rt.calls.Load(); got != 3 {
		t.Fatalf("retry after cooldown: %d total requests, want 3", got)
	}
	if _, err := publicKey(ctx, fixedJWKS, "k1"); err != nil || rt.calls.Load() != 3 {
		t.Fatal("fresh key refetched")
	}
}

func TestReauthenticateReservesAttemptsAtomically(t *testing.T) {
	oldCounter := counter
	counter = newMemoryStore()
	t.Cleanup(func() { counter = oldCounter })
	ctx := context.Background()
	var verified atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = Reauthenticate(ctx, 9, func() error { verified.Add(1); time.Sleep(5 * time.Millisecond); return errors.New("wrong") })
		}()
	}
	wg.Wait()
	if got := verified.Load(); got != reauthLimit {
		t.Fatalf("40 concurrent wrong passwords ran %d password checks, want %d", got, reauthLimit)
	}
	if err := Reauthenticate(ctx, 9, func() error { return nil }); !errors.Is(err, ErrTooManyAttempts) {
		t.Fatal("correct password accepted while locked out", err)
	}
	if err := Reauthenticate(ctx, 10, func() error { return nil }); err != nil {
		t.Fatal("other account affected", err)
	}
	old := now
	now = func() time.Time { return old().Add(reauthWindow + time.Second) }
	defer func() { now = old }()
	if err := Reauthenticate(ctx, 9, func() error { return nil }); err != nil {
		t.Fatal("window did not expire", err)
	}
}

func TestBindCommitRequiresSameLiveAdminSessionAndBrowser(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	start, err := StartGoogle(ctx, IntentBind, 1)
	if err != nil {
		t.Fatal(err)
	}
	state, code, nonce := f.authorize(start)
	base := f.claims
	f.claims = func(string) jwt.MapClaims { return base(nonce) }
	result, err := FinishGoogle(ctx, f.db, state, code, start.BrowserBinding)
	f.claims = base
	if err != nil || result.Ticket == "" {
		t.Fatal("bind callback did not return a ticket", err)
	}
	if _, err = lookup(ctx, f.db, ProviderGoogle, "https://accounts.google.com", "google-sub-owner"); !errors.Is(err, ErrNotBound) {
		t.Fatal("callback wrote the identity before the session commit")
	}
	yes := func(int64) bool { return true }
	// Each failed attempt consumes the ticket, so issue a fresh one per case.
	fresh := func() string {
		ticket, err := issueBindTicket(ctx, bindTicketRecord{1, digest(start.BrowserBinding), ProviderGoogle, "https://accounts.google.com", "google-sub-owner", "owner@example.org", policyID(nil)})
		if err != nil {
			t.Fatal(err)
		}
		return ticket
	}
	cases := map[string]func() error{
		"switched to another account": func() error { _, e := CommitBind(ctx, f.db, fresh(), start.BrowserBinding, 2, yes); return e },
		"logged out (no session)":     func() error { _, e := CommitBind(ctx, f.db, fresh(), start.BrowserBinding, 0, yes); return e },
		"admin role revoked or disabled": func() error {
			_, e := CommitBind(ctx, f.db, fresh(), start.BrowserBinding, 1, func(int64) bool { return false })
			return e
		},
		"other browser": func() error { _, e := CommitBind(ctx, f.db, fresh(), "other-browser", 1, yes); return e },
		"unknown ticket": func() error {
			_, e := CommitBind(ctx, f.db, "never-issued-ticket-value", start.BrowserBinding, 1, yes)
			return e
		},
	}
	for name, run := range cases {
		if run() == nil {
			t.Fatalf("%s: bind committed", name)
		}
	}
	if _, err = lookup(ctx, f.db, ProviderGoogle, "https://accounts.google.com", "google-sub-owner"); !errors.Is(err, ErrNotBound) {
		t.Fatal("a rejected commit wrote the identity")
	}
	if _, err = CommitBind(ctx, f.db, result.Ticket, start.BrowserBinding, 1, yes); err != nil {
		t.Fatal("valid commit failed", err)
	}
	if _, err = CommitBind(ctx, f.db, result.Ticket, start.BrowserBinding, 1, yes); err == nil {
		t.Fatal("bind ticket reused")
	}
	if account, err := lookup(ctx, f.db, ProviderGoogle, "https://accounts.google.com", "google-sub-owner"); err != nil || account != 1 {
		t.Fatal("committed identity missing", err)
	}
}
