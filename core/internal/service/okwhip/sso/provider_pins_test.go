package sso

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"
)

func TestProviderPinsAreExclusiveAndFailClosed(t *testing.T) {
	path := productionWithoutDeploymentValues(t)
	valid := SettingsInput{AllowedEmails: []string{" Google:Owner@Example.org "}}
	got, err := SaveSettings(valid)
	if err != nil || strings.Join(got.AllowedEmails, ",") != "google:owner@example.org" {
		t.Fatalf("normalized settings: %v %v", got.AllowedEmails, err)
	}
	if _, err = checkIdentity(ProviderGoogle, "OWNER@example.org", true); err != nil {
		t.Fatal(err)
	}
	for _, pair := range []struct {
		provider, address string
		verified          bool
	}{
		{ProviderAccess, "owner@example.org", true},
		{ProviderGoogle, "owner@example.org", false},
		{ProviderGoogle, "owner@example.org.invalid", true},
		{ProviderGoogle, "owner+other@example.org", true},
		{ProviderGoogle, "google:owner@example.org", true},
	} {
		if _, err := checkIdentity(pair.provider, pair.address, pair.verified); !errors.Is(err, ErrNotAllowed) {
			t.Fatalf("wrong identity accepted: %v %v", pair, err)
		}
	}
	for _, invalid := range [][]string{
		{"google:@example.org"}, {"cloudflare_access:"}, {"not_google:owner@example.org"},
		{"google:owner@example.org", "@example.org"}, {"owner@example.org", "google:owner@example.org"},
		{"google:a@example.org", "google:b@example.org"}, {"cloudflare_access:a@example.org", "cloudflare_access:a@example.org"},
	} {
		if _, err := SaveSettings(SettingsInput{AllowedEmails: invalid}); err == nil {
			t.Fatalf("invalid settings saved: %v", invalid)
		}
	}
	if _, err = checkIdentity(ProviderAccess, "owner@example.org", true); !errors.Is(err, ErrNotAllowed) {
		t.Fatal("invalid update broadened access")
	}
	if _, err = SaveSettings(SettingsInput{AllowedEmails: []string{"google:owner@example.org", "cloudflare_access:owner@example.org"}}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{ProviderGoogle, ProviderAccess} {
		if _, err := checkIdentity(p, "owner@example.org", true); err != nil {
			t.Fatal(p, err)
		}
	}
	if err := os.WriteFile(path, []byte(`{"allowed_emails":["google:owner@example.org","@example.org"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = checkIdentity(ProviderGoogle, "owner@example.org", true); !errors.Is(err, ErrInvalid) {
		t.Fatal("mixed stored policy must fail closed")
	}
}

func TestProviderPinsAtBindLoginAndRedemption(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	const g = "owner@example.org"
	const cf = "access@example.org"
	onlyGoogle := SettingsInput{AllowedEmails: []string{"google:" + g}}
	both := SettingsInput{AllowedEmails: []string{"google:" + g, "cloudflare_access:" + cf}}
	save := func(settings SettingsInput) {
		t.Helper()
		if _, err := SaveSettings(settings); err != nil {
			t.Fatal(err)
		}
	}
	access := func(address string) string { return f.accessToken(func(c jwt.MapClaims) { c["email"] = address }) }
	swapped := func(c jwt.MapClaims) { c["email"] = cf }
	save(both)
	if _, _, err := f.flow(IntentBind, 1, swapped); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("wrong Google bind: %v", err)
	}
	if err := f.accessBind(1, access(g)); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("wrong Access bind: %v", err)
	}
	nonce, browser, err := PrepareAccessBind(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	bt, err := FinishAccessBind(ctx, nonce, browser, access(cf))
	if err != nil {
		t.Fatal(err)
	}
	save(onlyGoogle)
	if m := Available(); !m.Google || m.Access || !m.Password {
		t.Fatalf("offered a provider without a pin: %+v", m)
	}
	if _, err = CommitBind(ctx, f.db, bt, browser, 1, func(int64) bool { return true }); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("stale bind: %v", err)
	}
	if err = f.accessBind(1, access(cf)); !errors.Is(err, ErrNotAllowed) {
		t.Fatal("unlisted provider", err)
	}
	save(both)
	if m := Available(); !m.Google || !m.Access || !m.Password {
		t.Fatalf("missing pinned provider: %+v", m)
	}
	if _, _, err = f.flow(IntentBind, 1, nil); err != nil {
		t.Fatal(err)
	}
	if err = f.accessBind(1, access(cf)); err != nil {
		t.Fatal(err)
	}
	if _, _, err = f.flow(IntentLogin, 0, swapped); !errors.Is(err, ErrNotAllowed) {
		t.Fatal("same Google subject with Access mailbox", err)
	}
	if _, err = AccessLogin(ctx, f.db, access(g)); !errors.Is(err, ErrNotAllowed) {
		t.Fatal("same Access subject with Google mailbox", err)
	}
	if _, _, err = f.flow(IntentLogin, 0, func(c jwt.MapClaims) { c["sub"] = "another-owner" }); !errors.Is(err, ErrNotBound) {
		t.Fatal("email cannot replace binding", err)
	}
	if _, _, err = f.flow(IntentLogin, 0, func(c jwt.MapClaims) { c["email_verified"] = false }); !errors.Is(err, ErrNotAllowed) {
		t.Fatal("unverified Google", err)
	}
	for _, stale := range []bool{false, true} {
		cb, start, err := f.flow(IntentLogin, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		ticket, browser, err := AccessLoginTicket(ctx, f.db, access(cf))
		if err != nil {
			t.Fatal(err)
		}
		if stale {
			save(onlyGoogle)
		}
		for _, v := range []struct{ ticket, browser, provider string }{{cb.Ticket, start.BrowserBinding, ProviderGoogle}, {ticket, browser, ProviderAccess}} {
			id, p, err := RedeemTicket(ctx, v.ticket, v.browser)
			if stale {
				if !errors.Is(err, ErrInvalid) {
					t.Fatal("stale", v.provider, err)
				}
			} else if id != 1 || p != v.provider || err != nil {
				t.Fatal("valid login", id, p, err)
			}
		}
	}
}
