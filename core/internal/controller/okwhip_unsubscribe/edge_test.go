package okwhip_unsubscribe_test

import (
	"fmt"
	"strings"
	"testing"
)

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
