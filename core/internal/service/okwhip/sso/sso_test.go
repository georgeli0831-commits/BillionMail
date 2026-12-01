package sso

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/golang-jwt/jwt/v5"
)

// Everything here is an isolated synthetic fixture: generated RSA keys, a
// local TLS server and a throwaway PostgreSQL schema. It is not a real
// Google or Cloudflare Access acceptance.

const (
	clientID  = "123456789012-syntheticfixture0000000000000000.apps.googleusercontent.com"
	publicURL = "https://console.example.org"
	accessAUD = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	team      = "okwhip-fixture.cloudflareaccess.com"
)

type fixture struct {
	t        *testing.T
	db       gdb.DB
	server   *httptest.Server
	key      *rsa.PrivateKey
	kid      string
	mu       sync.Mutex
	codes    map[string]string // code -> PKCE challenge
	claims   func(nonce string) jwt.MapClaims
	signWith func(jwt.MapClaims) string
}

func dbFixture(t *testing.T) gdb.DB {
	t.Helper()
	if os.Getenv("BM1_TEST_POSTGRES") != "true" {
		t.Skip("set BM1_TEST_POSTGRES=true for the isolated local PostgreSQL fixture")
	}
	ctx := context.Background()
	config := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(config)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("sso_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	config.Namespace = schema
	db, err := gdb.New(config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Close(ctx)
		_, _ = admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`)
		_ = admin.Close(ctx)
	})
	for _, sql := range []string{
		`CREATE TABLE account (account_id SERIAL PRIMARY KEY, username VARCHAR(64) NOT NULL UNIQUE, email VARCHAR(255) NOT NULL, status SMALLINT NOT NULL)`,
		`INSERT INTO account(username,email,status) VALUES('owner','owner@example.org',1),('second','second@example.org',1)`,
	} {
		if _, err = db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	for repeat := 0; repeat < 2; repeat++ {
		for _, sql := range SchemaStatements() {
			if _, err = db.Exec(ctx, sql); err != nil {
				t.Fatal(err)
			}
		}
	}
	return db
}

func newFixture(t *testing.T) *fixture {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, db: dbFixture(t), key: key, kid: "fixture-kid", codes: map[string]string{}}
	isolateSettings(t)
	f.signWith = func(c jwt.MapClaims) string {
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, c)
		token.Header["kid"] = f.kid
		raw, err := token.SignedString(f.key)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	mux := http.NewServeMux()
	jwks := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "kid": f.kid, "use": "sig", "alg": "RS256",
			"n": base64.RawURLEncoding.EncodeToString(f.key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(f.key.E)).Bytes()),
		}}})
	}
	mux.HandleFunc("/certs", jwks)
	mux.HandleFunc("/cdn-cgi/access/certs", jwks)
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.ParseForm() != nil {
			http.Error(w, "bad", 400)
			return
		}
		f.mu.Lock()
		challenge, ok := f.codes[r.PostForm.Get("code")]
		delete(f.codes, r.PostForm.Get("code"))
		f.mu.Unlock()
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != challenge || r.PostForm.Get("client_id") != clientID ||
			r.PostForm.Get("client_secret") != "synthetic-client-secret" || r.PostForm.Get("redirect_uri") != publicURL+"/api/okwhip/auth/google/callback" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "discarded", "id_token": f.signWith(f.claims(r.PostForm.Get("nonce_hint")))})
	})
	f.server = httptest.NewTLSServer(mux)
	t.Cleanup(f.server.Close)

	oldEndpoints, oldClient, oldStore, oldBase := googleEndpoints, newHTTPClient, store, accessBase
	t.Cleanup(func() {
		googleEndpoints, newHTTPClient, store, accessBase = oldEndpoints, oldClient, oldStore, oldBase
		resetJWKSCache()
	})
	resetJWKSCache()
	googleEndpoints.Auth = f.server.URL + "/auth"
	googleEndpoints.Token = f.server.URL + "/token"
	googleEndpoints.JWKS = f.server.URL + "/certs"
	googleEndpoints.Issuers = []string{"https://accounts.google.com", "accounts.google.com"}
	newHTTPClient = func() (*http.Client, error) { return f.server.Client(), nil }
	store = newMemoryStore()
	accessBase = func(team string) string { return f.server.URL }

	secret := filepath.Join(t.TempDir(), "google-secret")
	if err = os.WriteFile(secret, []byte("synthetic-client-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_PUBLIC_URL", publicURL)
	t.Setenv("BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_ID", clientID)
	t.Setenv("BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_SECRET_FILE", secret)
	t.Setenv("BILLIONMAIL_OKWHIP_ACCESS_TEAM_DOMAIN", team)
	t.Setenv("BILLIONMAIL_OKWHIP_ACCESS_AUD", accessAUD)
	f.claims = f.googleClaims("google-sub-owner", "owner@example.org")
	return f
}

func (f *fixture) googleClaims(sub, email string) func(string) jwt.MapClaims {
	return func(nonce string) jwt.MapClaims {
		return jwt.MapClaims{"iss": "https://accounts.google.com", "aud": clientID, "sub": sub, "email": email,
			"email_verified": true, "nonce": nonce, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()}
	}
}

// authorize simulates the user approving at Google: it returns the code and
// the nonce that Google would embed, taken from the real authorization URL.
func (f *fixture) authorize(start Start) (state, code, nonce string) {
	u, err := url.Parse(start.AuthURL)
	if err != nil {
		f.t.Fatal(err)
	}
	q := u.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("client_id") != clientID || q.Get("response_type") != "code" ||
		q.Get("redirect_uri") != publicURL+"/api/okwhip/auth/google/callback" || !strings.Contains(q.Get("scope"), "openid") {
		f.t.Fatalf("authorization request is not a PKCE OIDC code request: %s", start.AuthURL)
	}
	code = "code-" + q.Get("state")[:12]
	f.mu.Lock()
	f.codes[code] = q.Get("code_challenge")
	f.mu.Unlock()
	return q.Get("state"), code, q.Get("nonce")
}

// flow runs start -> authorize -> callback with the claims the fixture issues.
func (f *fixture) flow(intent string, accountID int64, mutate func(jwt.MapClaims)) (Callback, Start, error) {
	ctx := context.Background()
	start, err := StartGoogle(ctx, intent, accountID)
	if err != nil {
		return Callback{}, start, err
	}
	state, code, nonce := f.authorize(start)
	base := f.claims
	f.claims = func(string) jwt.MapClaims {
		c := base(nonce)
		if mutate != nil {
			mutate(c)
		}
		return c
	}
	defer func() { f.claims = base }()
	result, err := FinishGoogle(ctx, f.db, state, code, start.BrowserBinding)
	if err == nil && intent == IntentBind {
		// The settings page commits with the same account's live session.
		_, err = CommitBind(ctx, f.db, result.Ticket, start.BrowserBinding, accountID, func(int64) bool { return true })
	}
	return result, start, err
}

// accessBind runs prepare -> Access-protected navigation -> commit.
func (f *fixture) accessBind(accountID int64, assertion string) error {
	ctx := context.Background()
	nonce, browser, err := PrepareAccessBind(ctx, accountID)
	if err != nil {
		return err
	}
	ticket, err := FinishAccessBind(ctx, nonce, browser, assertion)
	if err != nil {
		return err
	}
	_, err = CommitBind(ctx, f.db, ticket, browser, accountID, func(int64) bool { return true })
	return err
}

func TestGoogleBindThenLoginIssuesSingleUseBrowserBoundTicket(t *testing.T) {
	f := newFixture(t)
	if _, _, err := f.flow(IntentLogin, 0, nil); !errors.Is(err, ErrNotBound) {
		t.Fatalf("unbound Google subject must not sign in: %v", err)
	}
	if result, _, err := f.flow(IntentBind, 1, nil); err != nil || result.Intent != IntentBind || result.AccountID != 1 {
		t.Fatalf("bind failed: %+v %v", result, err)
	}
	result, start, err := f.flow(IntentLogin, 0, nil)
	if err != nil || result.AccountID != 1 || result.Ticket == "" {
		t.Fatalf("bound login failed: %+v %v", result, err)
	}
	ctx := context.Background()
	if _, _, err = RedeemTicket(ctx, result.Ticket, "other-browser"); err == nil {
		t.Fatal("ticket accepted from another browser")
	}
	// The failed attempt consumed it: tickets are single use regardless.
	if _, _, err = RedeemTicket(ctx, result.Ticket, start.BrowserBinding); err == nil {
		t.Fatal("ticket reused")
	}
	result, start, _ = f.flow(IntentLogin, 0, nil)
	account, provider, err := RedeemTicket(ctx, result.Ticket, start.BrowserBinding)
	if err != nil || account != 1 || provider != ProviderGoogle {
		t.Fatalf("redeem failed: %d %s %v", account, provider, err)
	}
	if _, _, err = RedeemTicket(ctx, result.Ticket, start.BrowserBinding); err == nil {
		t.Fatal("ticket reused after success")
	}
}

func TestGoogleRejectsStateNonceTokenAndBindingViolations(t *testing.T) {
	f := newFixture(t)
	if _, _, err := f.flow(IntentBind, 1, nil); err != nil {
		t.Fatal(err)
	}
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	cases := map[string]func(jwt.MapClaims){
		"wrong nonce":     func(c jwt.MapClaims) { c["nonce"] = "attacker" },
		"missing nonce":   func(c jwt.MapClaims) { delete(c, "nonce") },
		"wrong audience":  func(c jwt.MapClaims) { c["aud"] = "other-client.apps.googleusercontent.com" },
		"wrong issuer":    func(c jwt.MapClaims) { c["iss"] = "https://evil.example.org" },
		"expired":         func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-5 * time.Minute).Unix() },
		"missing exp":     func(c jwt.MapClaims) { delete(c, "exp") },
		"missing iat":     func(c jwt.MapClaims) { delete(c, "iat") },
		"future iat":      func(c jwt.MapClaims) { c["iat"] = time.Now().Add(10 * time.Minute).Unix() },
		"empty subject":   func(c jwt.MapClaims) { c["sub"] = "" },
		"unbound subject": func(c jwt.MapClaims) { c["sub"] = "google-sub-stranger"; c["email"] = "owner@example.org" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			if _, _, err := f.flow(IntentLogin, 0, mutate); err == nil {
				t.Fatal("accepted")
			}
		})
	}
	signers := map[string]func(jwt.MapClaims) string{
		"alg none": func(c jwt.MapClaims) string {
			raw, _ := jwt.NewWithClaims(jwt.SigningMethodNone, c).SignedString(jwt.UnsafeAllowNoneSignatureType)
			return raw
		},
		"HS256 with public modulus": func(c jwt.MapClaims) string {
			token := jwt.NewWithClaims(jwt.SigningMethodHS256, c)
			token.Header["kid"] = f.kid
			raw, _ := token.SignedString(f.key.N.Bytes())
			return raw
		},
		"unknown kid": func(c jwt.MapClaims) string {
			token := jwt.NewWithClaims(jwt.SigningMethodRS256, c)
			token.Header["kid"] = "attacker-kid"
			raw, _ := token.SignedString(other)
			return raw
		},
		"right kid wrong key": func(c jwt.MapClaims) string {
			token := jwt.NewWithClaims(jwt.SigningMethodRS256, c)
			token.Header["kid"] = f.kid
			raw, _ := token.SignedString(other)
			return raw
		},
	}
	original := f.signWith
	for name, signer := range signers {
		t.Run(name, func(t *testing.T) {
			f.signWith = signer
			defer func() { f.signWith = original }()
			if _, _, err := f.flow(IntentLogin, 0, nil); err == nil {
				t.Fatal("accepted")
			}
		})
	}

	ctx := context.Background()
	t.Run("state reuse and browser mismatch", func(t *testing.T) {
		start, _ := StartGoogle(ctx, IntentLogin, 0)
		state, code, nonce := f.authorize(start)
		base := f.claims
		f.claims = func(string) jwt.MapClaims { return base(nonce) }
		defer func() { f.claims = base }()
		if _, err := FinishGoogle(ctx, f.db, state, code, "other-browser"); err == nil {
			t.Fatal("callback accepted from another browser")
		}
		if _, err := FinishGoogle(ctx, f.db, state, code, start.BrowserBinding); err == nil {
			t.Fatal("state reused")
		}
		if _, err := FinishGoogle(ctx, f.db, "never-issued-state", code, start.BrowserBinding); err == nil {
			t.Fatal("unknown state accepted")
		}
	})
	t.Run("PKCE verifier must match", func(t *testing.T) {
		start, _ := StartGoogle(ctx, IntentLogin, 0)
		state, code, _ := f.authorize(start)
		f.mu.Lock()
		f.codes[code] = "challenge-for-a-different-verifier"
		f.mu.Unlock()
		if _, err := FinishGoogle(ctx, f.db, state, code, start.BrowserBinding); err == nil {
			t.Fatal("code exchanged without matching verifier")
		}
	})
	t.Run("expired state", func(t *testing.T) {
		start, _ := StartGoogle(ctx, IntentLogin, 0)
		state, code, _ := f.authorize(start)
		old := now
		now = func() time.Time { return old().Add(stateTTL + time.Second) }
		defer func() { now = old }()
		if _, err := FinishGoogle(ctx, f.db, state, code, start.BrowserBinding); err == nil {
			t.Fatal("expired state accepted")
		}
	})
	t.Run("one subject cannot bind two accounts, one account one Google", func(t *testing.T) {
		if _, _, err := f.flow(IntentBind, 2, nil); !errors.Is(err, ErrAlreadyBound) {
			t.Fatalf("subject bound twice: %v", err)
		}
		if _, _, err := f.flow(IntentBind, 1, func(c jwt.MapClaims) { c["sub"] = "google-sub-second" }); !errors.Is(err, ErrAlreadyBound) {
			t.Fatalf("account bound twice: %v", err)
		}
	})
	t.Run("bind requires account and login forbids one", func(t *testing.T) {
		if _, err := StartGoogle(ctx, IntentBind, 0); err == nil {
			t.Fatal("anonymous bind start")
		}
		if _, err := StartGoogle(ctx, IntentLogin, 1); err == nil {
			t.Fatal("login start carrying an account")
		}
	})
	t.Run("unbind then login is refused", func(t *testing.T) {
		if err := Unbind(ctx, f.db, 1, ProviderGoogle); err != nil {
			t.Fatal(err)
		}
		if _, _, err := f.flow(IntentLogin, 0, nil); !errors.Is(err, ErrNotBound) {
			t.Fatalf("login after unbind: %v", err)
		}
	})
}

func (f *fixture) accessToken(mutate func(jwt.MapClaims)) string {
	c := jwt.MapClaims{"iss": f.server.URL, "aud": []string{accessAUD}, "sub": "access-sub-owner", "email": "owner@example.org",
		"type": "app", "iat": time.Now().Unix(), "nbf": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()}
	if mutate != nil {
		mutate(c)
	}
	return f.signWith(c)
}

func TestAccessRequiresSignedAssertionAndExplicitBinding(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := AccessLogin(ctx, f.db, f.accessToken(nil)); !errors.Is(err, ErrNotBound) {
		t.Fatalf("unbound Access subject signed in: %v", err)
	}
	if err := f.accessBind(1, f.accessToken(nil)); err != nil {
		t.Fatal(err)
	}
	if account, err := AccessLogin(ctx, f.db, f.accessToken(nil)); err != nil || account != 1 {
		t.Fatalf("bound Access login failed: %d %v", account, err)
	}
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	cases := map[string]string{
		"empty header":     "",
		"garbage":          "not-a-jwt",
		"wrong audience":   f.accessToken(func(c jwt.MapClaims) { c["aud"] = []string{strings.Repeat("b", 64)} }),
		"wrong issuer":     f.accessToken(func(c jwt.MapClaims) { c["iss"] = "https://other-team.cloudflareaccess.com" }),
		"expired":          f.accessToken(func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-5 * time.Minute).Unix() }),
		"not yet valid":    f.accessToken(func(c jwt.MapClaims) { c["nbf"] = time.Now().Add(10 * time.Minute).Unix() }),
		"service token":    f.accessToken(func(c jwt.MapClaims) { c["type"] = "service"; c["email"] = "" }),
		"no email":         f.accessToken(func(c jwt.MapClaims) { delete(c, "email") }),
		"unbound subject":  f.accessToken(func(c jwt.MapClaims) { c["sub"] = "access-sub-stranger" }),
		"same email other": f.accessToken(func(c jwt.MapClaims) { c["sub"] = "access-sub-x"; c["email"] = "second@example.org" }),
		"forged signature": func() string {
			token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"iss": f.server.URL, "aud": []string{accessAUD}, "sub": "access-sub-owner",
				"email": "owner@example.org", "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()})
			token.Header["kid"] = f.kid
			raw, _ := token.SignedString(other)
			return raw
		}(),
	}
	for name, assertion := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := AccessLogin(ctx, f.db, assertion); err == nil {
				t.Fatal("accepted")
			}
		})
	}
	if err := f.accessBind(2, f.accessToken(nil)); !errors.Is(err, ErrAlreadyBound) {
		t.Fatalf("Access subject bound to a second account: %v", err)
	}
}

func TestUnconfiguredProvidersAreHonestlyDisabled(t *testing.T) {
	for _, name := range []string{"BILLIONMAIL_OKWHIP_PUBLIC_URL", "BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_ID", "BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_SECRET_FILE", "BILLIONMAIL_OKWHIP_ACCESS_TEAM_DOMAIN", "BILLIONMAIL_OKWHIP_ACCESS_AUD"} {
		t.Setenv(name, "")
	}
	if m := Available(); !m.Password || m.Google || m.Access {
		t.Fatalf("unconfigured providers reported available: %+v", m)
	}
	if _, err := StartGoogle(context.Background(), IntentLogin, 0); !errors.Is(err, ErrDisabled) {
		t.Fatal("Google start without configuration")
	}
	if _, err := AccessLogin(context.Background(), nil, "x"); !errors.Is(err, ErrDisabled) {
		t.Fatal("Access login without configuration")
	}
	dir := t.TempDir()
	loose := filepath.Join(dir, "secret")
	_ = os.WriteFile(loose, []byte("synthetic-client-secret"), 0o644)
	t.Setenv("BILLIONMAIL_OKWHIP_PUBLIC_URL", publicURL)
	t.Setenv("BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_ID", clientID)
	t.Setenv("BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_SECRET_FILE", loose)
	if _, err := LoadGoogle(); err == nil {
		t.Fatal("group/world-readable client secret accepted")
	}
	for _, bad := range []string{"http://console.example.org", "https://console.example.org/path", "https://user@console.example.org", "javascript:alert(1)"} {
		t.Setenv("BILLIONMAIL_OKWHIP_PUBLIC_URL", bad)
		if _, err := PublicURL(); err == nil {
			t.Fatalf("unsafe public URL accepted: %s", bad)
		}
	}
	t.Setenv("BILLIONMAIL_OKWHIP_PUBLIC_URL", "http://127.0.0.1:4361")
	if value, err := PublicURL(); err != nil || value != "http://127.0.0.1:4361" {
		t.Fatal("local profile URL rejected")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_ACCESS_AUD", accessAUD)
	for _, bad := range []string{"evil.example.org", "a.b.cloudflareaccess.com", "team.cloudflareaccess.com.evil.org"} {
		t.Setenv("BILLIONMAIL_OKWHIP_ACCESS_TEAM_DOMAIN", bad)
		if _, err := LoadAccess(); err == nil {
			t.Fatalf("unsafe Access team accepted: %s", bad)
		}
	}
}

func TestAccessTopLevelTicketAndBindAreBrowserBoundAndSingleUse(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, _, err := AccessLoginTicket(ctx, f.db, f.accessToken(nil)); !errors.Is(err, ErrNotBound) {
		t.Fatalf("unbound Access subject got a ticket: %v", err)
	}
	if _, _, err := PrepareAccessBind(ctx, 0); err == nil {
		t.Fatal("anonymous bind prepared")
	}
	nonce, browser, err := PrepareAccessBind(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = FinishAccessBind(ctx, nonce, "other-browser", f.accessToken(nil)); err == nil {
		t.Fatal("bind finished from another browser")
	}
	if _, err = FinishAccessBind(ctx, nonce, browser, f.accessToken(nil)); err == nil {
		t.Fatal("bind nonce reused")
	}
	nonce, browser, _ = PrepareAccessBind(ctx, 1)
	if _, err = FinishAccessBind(ctx, nonce, browser, "forged"); err == nil {
		t.Fatal("bind accepted an unverified assertion")
	}
	if err = f.accessBind(1, f.accessToken(nil)); err != nil {
		t.Fatalf("bind failed: %v", err)
	}
	ticket, browser, err := AccessLoginTicket(ctx, f.db, f.accessToken(nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = RedeemTicket(ctx, ticket, "other-browser"); err == nil {
		t.Fatal("Access ticket redeemed by URL alone in another browser")
	}
	ticket, browser, _ = AccessLoginTicket(ctx, f.db, f.accessToken(nil))
	if account, provider, err := RedeemTicket(ctx, ticket, browser); err != nil || account != 1 || provider != ProviderAccess {
		t.Fatalf("Access ticket redeem failed: %d %s %v", account, provider, err)
	}
	old := now
	ticket, browser, _ = AccessLoginTicket(ctx, f.db, f.accessToken(nil))
	now = func() time.Time { return old().Add(ticketTTL + time.Second) }
	_, _, err = RedeemTicket(ctx, ticket, browser)
	now = old
	if err == nil {
		t.Fatal("expired ticket redeemed")
	}
}

func TestJWKSIsFixedAndUnknownKidRefreshIsRateLimited(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	var fetches int
	base := newHTTPClient
	newHTTPClient = func() (*http.Client, error) { fetches++; return base() }
	defer func() { newHTTPClient = base }()
	resetJWKSCache()
	// A token naming its own key location is still verified only against the
	// configured JWKS: jku/x5u headers are ignored, so a foreign key fails.
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"iss": f.server.URL, "aud": []string{accessAUD}, "sub": "access-sub-owner",
		"email": "owner@example.org", "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()})
	token.Header["kid"] = "attacker-kid"
	token.Header["jku"] = "https://evil.example.org/keys"
	token.Header["x5u"] = "https://evil.example.org/cert"
	raw, _ := token.SignedString(other)
	for i := 0; i < 5; i++ {
		if _, err := AccessLogin(ctx, f.db, raw); err == nil {
			t.Fatal("token with self-chosen key accepted")
		}
	}
	if fetches != 1 {
		t.Fatalf("unknown kid triggered %d JWKS fetches, want 1 within a minute", fetches)
	}
	// Key rotation: a new kid becomes valid after the minute-bounded refresh.
	f.kid = "rotated-kid"
	f.key = other
	old := now
	now = func() time.Time { return old().Add(2 * time.Minute) }
	defer func() { now = old }()
	if err := f.accessBind(1, f.accessToken(nil)); err != nil {
		t.Fatalf("rotated key not picked up: %v", err)
	}
}
