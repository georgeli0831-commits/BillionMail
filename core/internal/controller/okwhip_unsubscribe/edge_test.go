package okwhip_unsubscribe_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestProductionBrowserRequiresRecipientLink(t *testing.T) {
	f := newFixture(t)
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "production-v1")

	const path = "/api/okwhip/unsubscribe"
	const original = "browser@example.invalid"
	f.exec(t, `INSERT INTO bm_contacts(email,group_id,active) VALUES (?,1,1)`, original)
	active := f.issue(t, original, 1)
	expired := f.issue(t, "expired@example.invalid", 1)
	f.exec(t, `UPDATE okwhip_unsubscribe_tokens SET expires_at=? WHERE recipient=?`, time.Now().Add(-time.Hour).Unix(), "expired@example.invalid")

	t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", "false")
	noStore := func(headers http.Header) bool {
		return headers.Get("Cache-Control") == "no-store" && headers.Get("Referrer-Policy") == "no-referrer"
	}
	for _, query := range []string{"", "?token=" + url.QueryEscape(expired.Token)} {
		status, body, headers := f.request(t, "GET", path+query, "", "")
		if status != http.StatusOK || !noStore(headers) || strings.Contains(body, "<form") || !strings.Contains(body, "original email") {
			t.Fatalf("production help page must guide the recipient without an unsigned form: status %d", status)
		}
	}
	status, body, headers := f.request(t, "POST", path, "application/x-www-form-urlencoded", "confirm=yes")
	if status != http.StatusBadRequest || !noStore(headers) || strings.Contains(body, "<form") {
		t.Fatalf("browser confirmation without a recipient link must be rejected: status %d", status)
	}
	formPath := path + "?token=" + url.QueryEscape(active.Token)
	status, body, headers = f.request(t, "GET", formPath, "", "")
	if status != http.StatusOK || !noStore(headers) || !strings.Contains(body, `name="confirm"`) || strings.Contains(body, original) {
		t.Fatalf("recipient link must show a private confirmation form: status %d", status)
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_suppressions`) != 0 || f.count(t, `SELECT COUNT(*) FROM bm_contacts WHERE active=1`) != 1 {
		t.Fatal("viewing the confirmation or lacking proof changed unsubscribe state")
	}

	status, body, headers = f.request(t, "POST", path, "application/x-www-form-urlencoded", url.Values{"token": {active.Token}, "confirm": {"yes"}}.Encode())
	if status != http.StatusOK || !strings.Contains(body, "recorded") || headers.Get("Location") != "" || headers.Get("Set-Cookie") != "" {
		t.Fatalf("a valid recipient link must remain usable without issuance: status %d", status)
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_suppressions WHERE value=?`, original) != 1 ||
		f.count(t, `SELECT COUNT(*) FROM bm_contacts WHERE email=? AND active=0`, original) != 1 {
		t.Fatal("verified production browser consent did not record the exact opt-out")
	}
}

func TestPublicAbsentOrInactiveMembershipStillGloballySuppressed(t *testing.T) {
	f := newFixture(t)
	for _, group := range []int64{1, 999} {
		email := fmt.Sprintf("inactive-%d@example.invalid", group)
		if group == 1 {
			f.exec(t, `INSERT INTO bm_contacts(email,group_id,active) VALUES (?,1,0)`, email)
		}
		link := f.issue(t, email, group)
		status, body, _ := f.request(t, "POST", "/api/okwhip/unsubscribe?token="+link.Token, "application/x-www-form-urlencoded", "List-Unsubscribe=One-Click")
		if status != 200 || !strings.Contains(body, "recorded") {
			t.Fatal(status, body)
		}
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_suppressions`) != 2 || f.count(t, `SELECT COUNT(*) FROM okwhip_unsubscribe_audit`) != 2 || f.count(t, `SELECT COUNT(*) FROM unsubscribe_records`) != 0 {
		t.Fatal("inactive/absent membership blocked or duplicated opt-out")
	}
}
func TestLegacyOldRoutesMissingGlobalState503AndRollback(t *testing.T) {
	f := newFixture(t)
	raw := legacyToken(t, "old-missing@example.invalid", 1)
	f.exec(t, `INSERT INTO bm_contacts(email,group_id,active) VALUES ('old-missing@example.invalid',1,1)`)
	f.exec(t, `DROP TABLE okwhip_unsubscribe_audit`)
	for _, item := range []struct{ path, body string }{
		{"/api/unsubscribe_new", fmt.Sprintf(`{"jwt":%q}`, raw)},
		{"/api/unsubscribe", fmt.Sprintf(`{"jwt":%q,"group_id":[1]}`, raw)},
	} {
		status, body, headers := f.request(t, "POST", item.path, "application/json", item.body)
		if status != 503 || strings.Contains(body, `"success":true`) || headers.Get("Retry-After") == "" {
			t.Fatal(status, body, headers)
		}
	}
	if f.count(t, `SELECT COUNT(*) FROM bm_contacts WHERE active=1`) != 1 || f.count(t, `SELECT COUNT(*) FROM okwhip_suppressions`) != 0 {
		t.Fatal("missing global state partially applied legacy unsubscribe")
	}
}
func TestLegacyScopeHeaderTracksIssuanceWithoutGETWrites(t *testing.T) {
	f := newFixture(t)
	for _, enabled := range []string{"false", "true"} {
		t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", enabled)
		status, _, headers := f.request(t, "GET", "/api/okwhip/unsubscribe?legacy_mode=1", "", "")
		want := ""
		if enabled == "true" {
			want = "all-marketing"
		}
		if status != 200 || headers.Get("X-Unsubscribe-Scope") != want {
			t.Fatal(status, headers)
		}
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_suppressions`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_unsubscribe_audit`) != 0 {
		t.Fatal("scope GET mutated")
	}
}
