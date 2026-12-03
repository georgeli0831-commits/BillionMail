package okwhip_unsubscribe_test

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/glog"
	"github.com/golang-jwt/jwt/v5"
)

func legacyToken(t *testing.T, email string, group int) string {
	t.Helper()
	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"email": email, "group_id": group, "template_id": 11, "task_id": 17, "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte("synthetic-persisted-legacy-key"))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
func TestLegacyVerifiedLinksAndMissingStorageCompatibility(t *testing.T) {
	f := newFixture(t)
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "production-v1")
	raw := legacyToken(t, "legacy@example.invalid", 1)
	f.exec(t, `INSERT INTO bm_contacts(email,group_id,active) VALUES ('legacy@example.invalid',1,1),('legacy@example.invalid',2,1)`)
	status, body, _ := f.request(t, "GET", "/api/okwhip/unsubscribe?jwt="+url.QueryEscape(raw), "", "")
	if status != 200 || !strings.Contains(body, "Confirm unsubscribe") || f.count(t, `SELECT COUNT(*) FROM bm_contacts WHERE active=1`) != 2 {
		t.Fatal(status, body)
	}
	status, _, _ = f.request(t, "POST", "/api/okwhip/unsubscribe", "application/x-www-form-urlencoded", "jwt="+url.QueryEscape(raw)+"&confirm=yes")
	if status != 200 || f.count(t, `SELECT COUNT(*) FROM okwhip_suppressions`) != 1 || f.count(t, `SELECT COUNT(*) FROM bm_contacts WHERE group_id=2 AND active=1`) != 1 {
		t.Fatal("legacy public global + exact group", status)
	}
	f.exec(t, `UPDATE bm_contacts SET active=1`)
	f.exec(t, `DELETE FROM okwhip_suppressions`)
	f.exec(t, `DROP TABLE okwhip_unsubscribe_tokens`)
	status, body, _ = f.request(t, "POST", "/api/okwhip/unsubscribe?token="+url.QueryEscape(raw), "application/x-www-form-urlencoded", "List-Unsubscribe=One-Click")
	if status != 200 || !strings.Contains(body, "this mailing list") || f.count(t, `SELECT COUNT(*) FROM okwhip_suppressions`) != 0 || f.count(t, `SELECT COUNT(*) FROM bm_contacts WHERE group_id=1 AND active=0`) != 1 {
		t.Fatal("missing token relation legacy fallback", status, body)
	}
	invalid := raw[:len(raw)-2] + "xx"
	status, _, _ = f.request(t, "POST", "/api/okwhip/unsubscribe", "application/x-www-form-urlencoded", "jwt="+url.QueryEscape(invalid)+"&confirm=yes")
	if status != 200 || f.count(t, `SELECT COUNT(*) FROM bm_contacts WHERE group_id=2 AND active=1`) != 1 {
		t.Fatal("invalid legacy JWT accepted", status)
	}
}
func TestLegacyOldPOSTOffPreservedAndOnGlobal(t *testing.T) {
	f := newFixture(t)
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "production-v1")
	raw := legacyToken(t, "old-route@example.invalid", 1)
	f.exec(t, `INSERT INTO bm_contacts(email,group_id,active) VALUES ('old-route@example.invalid',1,1),('old-route@example.invalid',2,1)`)
	t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", "false")
	status, body, _ := f.request(t, "POST", "/api/unsubscribe_new", "application/json", fmt.Sprintf(`{"jwt":%q}`, raw))
	if status != 200 || !strings.Contains(body, `"success":true`) || f.count(t, `SELECT COUNT(*) FROM okwhip_suppressions`) != 0 {
		t.Fatal(status, body)
	}
	f.exec(t, `UPDATE bm_contacts SET active=1`)
	t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", "true")
	status, body, _ = f.request(t, "POST", "/api/unsubscribe_new", "application/json", fmt.Sprintf(`{"jwt":%q}`, raw))
	if status != 200 || !strings.Contains(body, `"success":true`) || f.count(t, `SELECT COUNT(*) FROM okwhip_suppressions`) != 1 || f.count(t, `SELECT COUNT(*) FROM bm_contacts WHERE group_id=2 AND active=1`) != 1 {
		t.Fatal(status, body)
	}
	status, body, _ = f.request(t, "POST", "/api/unsubscribe/user_group", "application/json", `{"email":"old-route@example.invalid"}`)
	if status != 200 || strings.Contains(body, `"success":true`) {
		t.Fatal("email-only group enumeration allowed", status, body)
	}
}
func TestLegacyMissingPersistedKeyGETDoesNotInitialize(t *testing.T) {
	f := newFixture(t)
	raw := legacyToken(t, "missing-key@example.invalid", 1)
	f.exec(t, `DELETE FROM bm_options`)
	f.exec(t, `CREATE FUNCTION reject_key_write() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'key must not initialize'; END $$`)
	f.exec(t, `CREATE TRIGGER reject_key_write BEFORE INSERT OR UPDATE ON bm_options FOR EACH ROW EXECUTE FUNCTION reject_key_write()`)
	status, body, _ := f.request(t, "GET", "/api/okwhip/unsubscribe?jwt="+url.QueryEscape(raw), "", "")
	if status != 200 || !strings.Contains(body, `name="email"`) || f.count(t, `SELECT COUNT(*) FROM bm_options`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_suppressions`) != 0 {
		t.Fatal("GET wrote missing signing key", status, body)
	}
}
func TestMissingTablesRetry503AndNoPrivateLogs(t *testing.T) {
	for _, table := range []string{"okwhip_unsubscribe_tokens", "okwhip_suppressions", "okwhip_unsubscribe_audit"} {
		t.Run(table, func(t *testing.T) {
			f := newFixture(t)
			link := f.issue(t, "private-log@example.invalid", 1)
			rawJWT := legacyToken(t, "private-log@example.invalid", 1)
			f.exec(t, `INSERT INTO bm_contacts(email,group_id,active) VALUES ('private-log@example.invalid',1,1)`)
			f.exec(t, "DROP TABLE "+table)
			var mu sync.Mutex
			var logs strings.Builder
			old := g.Log().GetConfig().Handlers
			g.Log().SetHandlers(func(ctx context.Context, in *glog.HandlerInput) {
				mu.Lock()
				defer mu.Unlock()
				logs.WriteString(in.ValuesContent())
			})
			t.Cleanup(func() { g.Log().SetHandlers(old...) })
			for _, form := range []string{"token=" + link.Token + "&confirm=yes", "manual=yes&email=private-log%40example.invalid"} {
				if table == "okwhip_unsubscribe_tokens" && strings.HasPrefix(form, "manual=") {
					continue
				}
				status, body, headers := f.request(t, "POST", "/api/okwhip/unsubscribe", "application/x-www-form-urlencoded", form)
				if status != 503 || headers.Get("Retry-After") == "" || !strings.Contains(body, "retry") || strings.Contains(body, "private-log@example.invalid") || strings.Contains(body, link.Token) {
					t.Fatal(status, body, headers)
				}
			}
			if table != "okwhip_unsubscribe_tokens" {
				status, _, _ := f.request(t, "POST", "/api/okwhip/unsubscribe", "application/x-www-form-urlencoded", "jwt="+url.QueryEscape(rawJWT)+"&confirm=yes")
				if status != 503 {
					t.Fatal("existing token storage degraded legacy to group-only", status)
				}
			}
			mu.Lock()
			captured := logs.String()
			mu.Unlock()
			if !strings.Contains(captured, "reason=storage") || strings.Contains(captured, "private-log@example.invalid") || strings.Contains(captured, link.Token) || strings.Contains(captured, rawJWT) {
				t.Fatal("private log data", captured)
			}
			if f.count(t, `SELECT COUNT(*) FROM bm_contacts WHERE active=1`) != 1 {
				t.Fatal("missing table partially opted out")
			}
			exists, err := f.db.GetValue(context.Background(), "SELECT to_regclass(?)", table)
			if err != nil || (exists != nil && exists.String() != "") {
				t.Fatal("consumer created missing table", exists, err)
			}
		})
	}
}
