package okwhip_unsubscribe_test

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestPublicCookieFreeOneClickAndReadOnlyGET(t *testing.T) {
	f := newFixture(t)
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "production-v1")
	t.Setenv("BILLIONMAIL_OKWHIP_BM2_ENABLED", "true")
	f.exec(t, `INSERT INTO bm_contacts(email,group_id,active) VALUES ('Original@Example.Invalid',1,1),('Original@Example.Invalid',2,1)`)
	link := f.issue(t, "Original@Example.Invalid", 1)
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_U2_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(flag, "false")
	}
	f.exec(t, `CREATE FUNCTION reject_get_mutation() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'GET must not mutate'; END $$`)
	tables := []string{"bm_contacts", "bm_options", "okwhip_suppressions", "okwhip_unsubscribe_tokens", "okwhip_unsubscribe_audit", "okwhip_unsubscribe_limits", "unsubscribe_records"}
	for _, table := range tables {
		f.exec(t, "CREATE TRIGGER reject_get BEFORE INSERT OR UPDATE OR DELETE ON "+table+" FOR EACH ROW EXECUTE FUNCTION reject_get_mutation()")
	}
	path := "/api/okwhip/unsubscribe?token=" + link.Token
	status, body, headers := f.request(t, "GET", path, "", "")
	if status != 200 || !strings.Contains(body, "Stop all marketing emails") || headers.Get("Cache-Control") != "no-store" || headers.Get("Referrer-Policy") != "no-referrer" || headers.Get("X-Robots-Tag") != "noindex, nofollow" {
		t.Fatal(status, body, headers)
	}
	for _, table := range tables {
		f.exec(t, "DROP TRIGGER reject_get ON "+table)
	}
	status, body, headers = f.request(t, "POST", path, "application/x-www-form-urlencoded", "List-Unsubscribe=One-Click")
	if status != 200 || headers.Get("Location") != "" || headers.Get("Set-Cookie") != "" || !strings.Contains(body, "recorded") {
		t.Fatal(status, body, headers)
	}
	if f.count(t, `SELECT COUNT(*) FROM bm_contacts WHERE group_id=1 AND active=0`) != 1 || f.count(t, `SELECT COUNT(*) FROM bm_contacts WHERE group_id=2 AND active=1`) != 1 {
		t.Fatal("wrong group opted out")
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_suppressions WHERE value='original@example.invalid' AND created_by='public'`) != 1 || f.count(t, `SELECT COUNT(*) FROM okwhip_unsubscribe_audit WHERE actor='public'`) != 1 || f.count(t, `SELECT COUNT(*) FROM okwhip_webhook_source`) != 1 {
		t.Fatal("atomic policy/audit/group/BM2 not recorded")
	}
	var multipartBody bytes.Buffer
	writer := multipart.NewWriter(&multipartBody)
	_ = writer.WriteField("List-Unsubscribe", "One-Click")
	_ = writer.Close()
	status, _, _ = f.request(t, "POST", path, writer.FormDataContentType(), multipartBody.String())
	if status != 200 {
		t.Fatal("multipart replay rejected", status)
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_unsubscribe_audit`) != 1 || f.count(t, `SELECT COUNT(*) FROM unsubscribe_records`) != 1 || f.count(t, `SELECT COUNT(*) FROM okwhip_webhook_source`) != 1 {
		t.Fatal("repeat created duplicate records")
	}
	f.exec(t, `DELETE FROM okwhip_suppressions`)
	status, _, _ = f.request(t, "POST", path, "application/x-www-form-urlencoded", "List-Unsubscribe=One-Click")
	if status != 200 || f.count(t, `SELECT COUNT(*) FROM okwhip_suppressions`) != 1 || f.count(t, `SELECT COUNT(*) FROM okwhip_unsubscribe_audit`) != 2 {
		t.Fatal("valid token did not re-add removed suppression", status)
	}
}

func TestPublicUnknownExpiredAndInvalidManual(t *testing.T) {
	f := newFixture(t)
	link := f.issue(t, "expiry@example.invalid", 1)
	f.exec(t, `UPDATE okwhip_unsubscribe_tokens SET expires_at=?`, time.Now().Add(-time.Second).Unix())
	for _, token := range []string{link.Token, strings.Repeat("x", 43), "<script>alert(1)</script>"} {
		status, body, _ := f.request(t, "GET", "/api/okwhip/unsubscribe?token="+url.QueryEscape(token), "", "")
		if status != 200 || !strings.Contains(body, `name="email"`) || strings.Contains(body, "<script>") {
			t.Fatal(status, body)
		}
	}
	for _, form := range []string{"manual=yes&email=example.invalid", "manual=yes&email=Jane+%3Cjane%40example.invalid%3E", "manual=yes&email=a%40example.invalid%2Cb%40example.invalid"} {
		status, _, _ := f.request(t, "POST", "/api/okwhip/unsubscribe", "application/x-www-form-urlencoded", form)
		if status != 400 {
			t.Fatal("invalid exact email accepted", status)
		}
	}
	status, _, _ := f.request(t, "POST", "/api/okwhip/unsubscribe", "application/x-www-form-urlencoded", "manual=yes&email="+strings.Repeat("a", 2100))
	if status != http.StatusRequestEntityTooLarge {
		t.Fatal("body limit", status)
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_suppressions`) != 0 {
		t.Fatal("invalid request mutated policy")
	}
}

func TestPublicManualAllMembershipsAndPrivacy(t *testing.T) {
	f := newFixture(t)
	t.Setenv("BILLIONMAIL_OKWHIP_BM2_ENABLED", "true")
	f.exec(t, `INSERT INTO bm_contacts(email,group_id,active) VALUES (' Exact@BÜCHER.Example ',1,1),('exact@xn--bcher-kva.example',2,1),('other@bücher.example',1,1)`)
	status, body, _ := f.request(t, "POST", "/api/okwhip/unsubscribe", "application/x-www-form-urlencoded", "manual=yes&email=exact%40xn--bcher-kva.example")
	if status != 200 || f.count(t, `SELECT COUNT(*) FROM bm_contacts WHERE active=0`) != 2 || f.count(t, `SELECT COUNT(*) FROM okwhip_webhook_source`) != 2 {
		t.Fatal(status, body)
	}
	status, absent, _ := f.request(t, "POST", "/api/okwhip/unsubscribe", "application/x-www-form-urlencoded", "manual=yes&email=absent%40example.invalid")
	if status != 200 || body != absent {
		t.Fatal("membership disclosed", status, body, absent)
	}
	for i := 0; i < 12; i++ {
		status, _, _ = f.request(t, "POST", "/api/okwhip/unsubscribe", "application/x-www-form-urlencoded", "manual=yes&email=exact%40xn--bcher-kva.example")
		if status != 200 {
			t.Fatal("already blocked retry must succeed", status)
		}
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_unsubscribe_audit`) != 2 || f.count(t, `SELECT COUNT(*) FROM unsubscribe_records`) != 2 {
		t.Fatal("manual repeats duplicated records")
	}
}

func TestPublicBM2FailureRollsBackEverything(t *testing.T) {
	f := newFixture(t)
	t.Setenv("BILLIONMAIL_OKWHIP_BM2_ENABLED", "true")
	f.exec(t, `INSERT INTO bm_contacts(email,group_id,active) VALUES ('rollback@example.invalid',1,1)`)
	link := f.issue(t, "rollback@example.invalid", 1)
	f.exec(t, `CREATE FUNCTION reject_capture() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic capture failure'; END $$`)
	f.exec(t, `CREATE TRIGGER reject_capture BEFORE INSERT ON okwhip_webhook_source FOR EACH ROW EXECUTE FUNCTION reject_capture()`)
	status, body, _ := f.request(t, "POST", "/api/okwhip/unsubscribe?token="+link.Token, "application/x-www-form-urlencoded", "List-Unsubscribe=One-Click")
	if status != 503 || strings.Contains(body, "rollback@example.invalid") || strings.Contains(body, link.Token) {
		t.Fatal(status, body)
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_suppressions`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_unsubscribe_audit`) != 0 || f.count(t, `SELECT COUNT(*) FROM unsubscribe_records`) != 0 || f.count(t, `SELECT COUNT(*) FROM bm_contacts WHERE active=1`) != 1 {
		t.Fatal("partial transaction committed")
	}
	if _, err := f.store.Lookup(context.Background(), link.Token); err != nil {
		t.Fatal("failed transaction consumed valid token", err)
	}
}
