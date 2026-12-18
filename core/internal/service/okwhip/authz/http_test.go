package authz_test

import (
	"billionmail-core/internal/model"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/outboundpolicy"
	"billionmail-core/internal/service/public"
	"bytes"
	"context"
	"encoding/json"
	"testing"
)

func TestLiveMiddlewareAndPostgresRoles(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM1_ENABLED", "true")
	f := httpFixture(t)
	ctx := context.Background()
	t.Run("actual-aggregate-reads", func(t *testing.T) {
		for _, endpoint := range authz.ReadonlyEndpoints() {
			status, result := f.request(t, endpoint.Method, aggregatePath(endpoint.Path), "reader", nil)
			if status != 200 || result["code"] != float64(0) {
				t.Fatalf("aggregate %s %d %#v", endpoint.Path, status, result)
			}
			data, ok := result["data"].(map[string]interface{})
			if !ok {
				t.Fatalf("missing actual aggregate data %#v", result)
			}
			if endpoint.Path == "/api/batch_mail/task/overview" && (data["sends"] != float64(2) || data["delivered"] != float64(1)) {
				t.Fatal("fixture aggregates missing", data)
			}
			if endpoint.Path == "/api/batch_mail/task/send_count" && data["total_sent"] != float64(2) {
				t.Fatal("fixture task counts missing", data)
			}
			if endpoint.Path == "/api/batch_mail/api/overview_stats" && data["total_send"] != float64(0) {
				t.Fatal("fixture API counts missing", data)
			}
		}
	})
	t.Run("all-other-protected-endpoints-denied", func(t *testing.T) {
		before := f.hits.Load()
		for _, endpoint := range f.catalog.Endpoints() {
			if authz.Exempt(endpoint.Method, endpoint.Path) || authz.IsReadonly(endpoint.Method, endpoint.Path) {
				continue
			}
			status, _ := f.request(t, endpoint.Method, endpoint.Path, "reader", map[string]interface{}{})
			if status != 403 {
				t.Fatalf("readonly allowed %s %s: %d", endpoint.Method, endpoint.Path, status)
			}
		}
		if f.hits.Load() != before {
			t.Fatal("denied endpoint reached a handler")
		}
	})
	t.Run("admin-cold-warm-and-unknown", func(t *testing.T) {
		public.SetCache("ACCOUNT_ROLES_1", []model.Role{{RoleName: "readonly", Status: 1}}, 20)
		for repeat := 0; repeat < 2; repeat++ {
			status, result := f.request(t, "GET", aggregatePath("/api/batch_mail/task/overview"), "admin", nil)
			if status != 200 || result["code"] != float64(0) {
				t.Fatal(status, result)
			}
		}
		before := f.hits.Load()
		status, _ := f.request(t, "GET", "/api/bm4-unlisted", "admin", nil)
		if status != 403 || f.hits.Load() != before {
			t.Fatal("unknown admin route allowed")
		}
	})
	t.Run("same-token-immediate-revocation", func(t *testing.T) {
		public.SetCache("ACCOUNT_ROLES_2", []model.Role{{RoleName: "admin", Status: 1}}, 20)
		path := aggregatePath("/api/batch_mail/task/overview")
		mutations := [][2]string{
			{`DELETE FROM account_role WHERE account_id=2`, `INSERT INTO account_role(account_id,role_id) SELECT 2,role_id FROM role WHERE role_name='readonly'`},
			{`UPDATE role SET status=0 WHERE role_name='readonly'`, `UPDATE role SET status=1 WHERE role_name='readonly'`},
			{`UPDATE account SET status=0 WHERE account_id=2`, `UPDATE account SET status=1 WHERE account_id=2`},
			{`ALTER TABLE account_role RENAME TO bm4_hidden_bindings`, `ALTER TABLE bm4_hidden_bindings RENAME TO account_role`},
		}
		for _, mutation := range mutations {
			status, _ := f.request(t, "GET", path, "reader", nil)
			if status != 200 {
				t.Fatal("precondition", status)
			}
			execSQL(t, f.db, mutation[0])
			status, _ = f.request(t, "GET", path, "reader", nil)
			execSQL(t, f.db, mutation[1])
			if status != 401 {
				t.Fatalf("cached/claimed role retained access after %s: %d", mutation[0], status)
			}
		}
	})
	t.Run("same-admin-token-immediate-revocation", func(t *testing.T) {
		path := aggregatePath("/api/batch_mail/task/overview")
		public.SetCache("ACCOUNT_ROLES_1", []model.Role{{RoleName: "admin", Status: 1}}, 20)
		for _, mutation := range [][2]string{
			{`DELETE FROM account_role WHERE account_id=1`, `INSERT INTO account_role(account_id,role_id) SELECT 1,role_id FROM role WHERE role_name='admin'`},
			{`UPDATE role SET status=0 WHERE role_name='admin'`, `UPDATE role SET status=1 WHERE role_name='admin'`},
			{`UPDATE account SET status=0 WHERE account_id=1`, `UPDATE account SET status=1 WHERE account_id=1`},
		} {
			status, _ := f.request(t, "GET", path, "admin", nil)
			if status != 200 {
				t.Fatal("admin precondition", status)
			}
			execSQL(t, f.db, mutation[0])
			status, _ = f.request(t, "GET", path, "admin", nil)
			execSQL(t, f.db, mutation[1])
			if status != 401 {
				t.Fatal("admin shortcut retained revoked access", mutation[0], status)
			}
		}
	})
	t.Run("permission-status-and-query-failure", func(t *testing.T) {
		path := aggregatePath("/api/batch_mail/task/overview")
		execSQL(t, f.db, `UPDATE permission SET status=0`)
		status, _ := f.request(t, "GET", path, "reader", nil)
		execSQL(t, f.db, `UPDATE permission SET status=1`)
		if status != 403 {
			t.Fatal("disabled permission accepted", status)
		}
		execSQL(t, f.db, `ALTER TABLE permission RENAME TO bm4_hidden_permissions`)
		status, _ = f.request(t, "GET", path, "reader", nil)
		execSQL(t, f.db, `ALTER TABLE bm4_hidden_permissions RENAME TO permission`)
		if status != 403 {
			t.Fatal("permission DB failure accepted", status)
		}
	})
	t.Run("language-write-denied-without-mutation", func(t *testing.T) {
		before := f.hits.Load()
		for role, want := range map[string]int{"": 401, "reader": 403} {
			status, _ := f.request(t, "POST", "/api/languages/set", role, map[string]string{"language": "fr"})
			if status != want {
				t.Fatal(role, status)
			}
		}
		value, err := f.db.GetValue(ctx, `SELECT value FROM bm_options WHERE name='CurrentLanguage'`)
		if err != nil || value.String() != `en` || count(t, f.db, "operation_log") != 0 || f.hits.Load() != before {
			t.Fatal("rejected language write mutated state", err)
		}
		status, _ := f.request(t, "POST", "/api/languages/set", "admin", nil)
		if status != 200 || f.hits.Load() != before+1 {
			t.Fatal("admin language permission missing", status)
		}
	})
	t.Run("public-key-auth-and-exact-method", func(t *testing.T) {
		before := f.hits.Load()
		// Disabled consoles reject before API-key validation. Never enable delivery here.
		enabled := outboundpolicy.MessagesEnabled()
		want := float64(503)
		if enabled {
			want = 1001
		}
		status, result := f.request(t, "POST", "/api/batch_mail/api/send", "", map[string]string{"recipient": "synthetic@example.invalid"})
		if status != 200 || result["code"] != want {
			t.Fatal("send admission", status, result)
		}
		status, result = f.request(t, "POST", "/api/batch_mail/api/batch_send", "", map[string]interface{}{"recipients": []string{"synthetic@example.invalid"}})
		if status != 200 || result["code"] != want {
			t.Fatal("batch admission", status, result)
		}
		status, result = f.request(t, "POST", "/api/okwhip/v1/send_many", "", map[string]interface{}{"items": []map[string]string{{"recipient": "synthetic@example.invalid", "external_id": "fixture-one"}}})
		if status != 200 || (!enabled && result["code"] != want) {
			t.Fatal("BM1 admission", status, result)
		}
		items, ok := result["data"].([]interface{})
		if enabled && (!ok || len(items) != 1 || items[0].(map[string]interface{})["code"] != want) {
			t.Fatal("BM1 bypassed per-item API key", result)
		}
		status, _ = f.request(t, "GET", "/api/login", "", nil)
		if status != 401 || f.hits.Load() != before {
			t.Fatal("wrong-method exemption", status)
		}
		for _, endpoint := range authz.PublicEndpoints() {
			if endpoint.Path == "/api/batch_mail/api/send" || endpoint.Path == "/api/batch_mail/api/batch_send" || endpoint.Path == "/api/okwhip/v1/send_many" {
				continue
			}
			status, result := f.request(t, endpoint.Method, endpoint.Path, "", nil)
			if status != 200 || result["sentinel"] != true {
				t.Fatal("public endpoint lost exemption", endpoint, status, result)
			}
		}
	})
	t.Run("disabled-mode-and-legacy-cold-warm-role-context", func(t *testing.T) {
		t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "")
		for repeat := 0; repeat < 2; repeat++ {
			status, result := f.request(t, "POST", "/api/batch_mail/task/delete", "legacy", nil)
			roles, ok := result["roles"].([]interface{})
			if status != 200 || !ok || len(roles) != 1 || roles[0] != "readonly" {
				t.Fatal("legacy cold/warm context", status, result)
			}
		}
		status, result := f.request(t, "POST", "/api/languages/set", "", nil)
		if status != 200 || result["sentinel"] != true {
			t.Fatal("disabled legacy language auth changed", status, result)
		}
	})
	t.Run("disabled-lookup-error-keeps-legacy-response-bytes", func(t *testing.T) {
		t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "")
		_, _ = public.Cache.Remove(ctx, "ACCOUNT_ROLES_3")
		execSQL(t, f.db, `ALTER TABLE account_role RENAME TO bm4_hidden_legacy_bindings`)
		status, raw := f.responseBytes(t, "POST", "/api/batch_mail/task/delete", "legacy", nil)
		execSQL(t, f.db, `ALTER TABLE bm4_hidden_legacy_bindings RENAME TO account_role`)
		expected := public.CodeMap[401]
		expected.Msg = "failed to get account roles"
		legacy, err := json.Marshal(expected)
		if err != nil || status != 200 || !bytes.Equal(bytes.TrimSpace(raw), legacy) {
			t.Fatalf("disabled error response changed: status=%d got=%s want=%s err=%v", status, raw, legacy, err)
		}
	})
	if count(t, f.db, "api_mail_logs") != 0 || count(t, f.db, "bm_contacts") != 0 {
		t.Fatal("rejected requests created mail/contact rows")
	}
}
