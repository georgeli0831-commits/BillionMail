package okwhip_auth

// Okwhip modification, 2026-12-01: every optional sign-in ends in the same
// shared workspace session as the password login. This drives the final
// step of the Google/Access callback (issue) through a real GoFrame server,
// file session storage, PostgreSQL accounts and Redis revocation, then checks
// restore, logout, the failure path and the owner settings endpoints.
// Synthetic fixtures only; no real provider is contacted.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	v1 "billionmail-core/api/okwhip_auth/v1"
	"billionmail-core/internal/service/middlewares"
	"billionmail-core/internal/service/okwhip/workspace"
	"billionmail-core/internal/service/public"
	service "billionmail-core/internal/service/rbac"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	_ "github.com/gogf/gf/contrib/nosql/redis/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/database/gredis"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/os/gsession"
	"golang.org/x/crypto/bcrypt"
)

const ownerPassword = "synthetic-owner-password"

type fixture struct {
	base    string
	account int64
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	if os.Getenv("UM_TEST_POSTGRES") != "true" || os.Getenv("BM1_TEST_REDIS") != "true" {
		t.Skip("isolated PG (UM_TEST_POSTGRES) and Redis (BM1_TEST_REDIS) fixtures required")
	}
	ctx := context.Background()
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "production-v1")
	for _, name := range []string{"BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_ID", "BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_SECRET_FILE", "BILLIONMAIL_OKWHIP_ACCESS_TEAM_DOMAIN", "BILLIONMAIL_OKWHIP_ACCESS_AUD"} {
		t.Setenv(name, "")
	}
	gredis.SetConfig(&gredis.Config{Address: "127.0.0.1:26389"})

	root := t.TempDir()
	for _, dir := range []string{"core", "session", "conf/supplier"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("DBPASS=synthetic-db-part\nREDISPASS=synthetic-redis-part\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	previousRoot := public.ROOT_PATH
	public.ROOT_PATH = filepath.Join(root, "core")
	t.Cleanup(func() { public.ROOT_PATH = previousRoot })
	// askai.SUPPLIER_CONFIG_PATH is relative ("../conf/supplier"): run from
	// root/core so saved settings land in this test's private directory.
	wd, _ := os.Getwd()
	if err := os.Chdir(filepath.Join(root, "core")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	t.Setenv("BILLIONMAIL_AI_MASTER_KEY_FILE", filepath.Join(root, "conf", "supplier", ".ai-master-key"))

	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("okwhip_auth_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	node.Namespace = schema
	if err := gdb.SetConfig(gdb.Config{"default": {node}}); err != nil {
		t.Fatal(err)
	}
	db := g.DB()
	t.Cleanup(func() {
		_ = db.Close(ctx)
		_, _ = admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`)
		_ = admin.Close(ctx)
	})
	hash, _ := bcrypt.GenerateFromPassword([]byte(ownerPassword), bcrypt.MinCost)
	for _, statement := range []string{
		`CREATE TABLE account(account_id BIGSERIAL PRIMARY KEY,username VARCHAR(64) UNIQUE NOT NULL,password VARCHAR(255) NOT NULL,email VARCHAR(255) NOT NULL DEFAULT '',status SMALLINT NOT NULL DEFAULT 1,language VARCHAR(16) NOT NULL DEFAULT '',last_login_time BIGINT NOT NULL DEFAULT 0,create_time BIGINT NOT NULL DEFAULT 0,update_time BIGINT NOT NULL DEFAULT 0)`,
		`CREATE TABLE role(role_id BIGSERIAL PRIMARY KEY,role_name VARCHAR(64) UNIQUE NOT NULL,description TEXT NOT NULL DEFAULT '',status SMALLINT NOT NULL DEFAULT 1,create_time BIGINT NOT NULL DEFAULT 0,update_time BIGINT NOT NULL DEFAULT 0)`,
		`CREATE TABLE account_role(account_id BIGINT NOT NULL,role_id BIGINT NOT NULL,PRIMARY KEY(account_id,role_id))`,
		`INSERT INTO role(role_name,status) VALUES ('admin',1),('readonly',1)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	f := &fixture{}
	row, err := db.GetOne(ctx, `INSERT INTO account(username,password,status) VALUES ('synthetic-owner',?,1) RETURNING account_id`, string(hash))
	if err != nil {
		t.Fatal(err)
	}
	f.account = row["account_id"].Int64()
	if _, err := db.Exec(ctx, `INSERT INTO account_role(account_id,role_id) SELECT ?,role_id FROM role WHERE role_name='admin'`, f.account); err != nil {
		t.Fatal(err)
	}

	s := g.Server(fmt.Sprintf("okwhip-auth-%d", time.Now().UnixNano()))
	s.SetSessionStorage(gsession.NewStorageFile(filepath.Join(root, "session"), time.Hour))
	s.SetSessionIdName(workspace.SessionName)
	s.SetAddr("127.0.0.1:0")
	s.SetDumpRouterMap(false)
	s.SetLogStdout(false)
	// Stands in for a redeemed Google/Access ticket: Exchange and CFLogin
	// both end in issue() once the ticket checks (covered in package sso) pass.
	s.BindHandler("POST:/test/issue", func(r *ghttp.Request) {
		res, _ := issue(r.Context(), &v1.LoginRes{}, f.account, "google")
		r.Response.WriteJson(res)
	})
	s.Group("/api", func(group *ghttp.RouterGroup) {
		group.Middleware(service.JWT().JWTAuthMiddleware)
		group.Middleware(middlewares.HandleApiResponse)
		group.Bind(NewV1())
	})
	workspace.Register(s)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	f.base = fmt.Sprintf("http://127.0.0.1:%d", s.GetListenedPort())
	t.Setenv("BILLIONMAIL_OKWHIP_PUBLIC_URL", f.base)
	return f
}

type response struct {
	status  int
	body    map[string]any
	raw     string
	cookies map[string]*http.Cookie
}

func (f *fixture) do(t *testing.T, method, path string, headers map[string]string, body string) response {
	t.Helper()
	req, err := http.NewRequest(method, f.base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := response{status: resp.StatusCode, raw: string(raw), cookies: map[string]*http.Cookie{}}
	_ = json.Unmarshal(raw, &out.body)
	for _, cookie := range resp.Cookies() {
		out.cookies[cookie.Name] = cookie
	}
	return out
}

func sid(value string) map[string]string {
	return map[string]string{"Cookie": workspace.SessionName + "=" + value}
}

func TestThirdPartySignInJoinsTheSharedWorkspaceSession(t *testing.T) {
	f := newFixture(t)
	planted := strings.Repeat("b", 64)
	res := f.do(t, "POST", "/test/issue", sid(planted), "")
	data, _ := res.body["data"].(map[string]any)
	ws, session := res.cookies[workspace.CookieName], res.cookies[workspace.SessionName]
	if res.status != 200 || data == nil || data["token"] == "" || ws == nil || session == nil || ws.Value != session.Value || ws.Value == planted {
		t.Fatalf("callback sign-in did not start one fresh shared session: %d %s %v", res.status, res.raw, res.cookies)
	}
	id, token := ws.Value, data["token"].(string)
	refresh, _ := data["refreshToken"].(string)

	if got := f.do(t, "POST", workspace.InspectPath, sid(id), ""); got.status != 200 || strings.Contains(got.raw, token) {
		t.Fatalf("N2O admin cannot see the callback session (or saw a token): %d %s", got.status, got.raw)
	}
	restored := f.do(t, "POST", workspace.RestorePath, map[string]string{"Cookie": workspace.SessionName + "=" + id, "Origin": f.base, "Content-Type": "application/json", "X-Okwhip-Login": "1"}, "{}")
	if rdata, _ := restored.body["data"].(map[string]any); restored.status != 200 || rdata == nil || rdata["token"] == "" {
		t.Fatalf("restore after callback sign-in: %d %s", restored.status, restored.raw)
	}
	if refresh != "" {
		if _, err := service.JWT().ParseRefreshToken(refresh); err == nil {
			t.Fatal("restore did not rotate the callback refresh token")
		}
	}
	out := f.do(t, "POST", workspace.LogoutPath, sid(id), "")
	if out.status != 200 || out.cookies[workspace.CookieName] == nil || out.cookies[workspace.CookieName].MaxAge >= 0 {
		t.Fatalf("logout of callback session: %d %s", out.status, out.raw)
	}
	if got := f.do(t, "POST", workspace.InspectPath, sid(id), ""); got.status != 401 {
		t.Fatal("callback session survived logout")
	}
	if _, err := service.JWT().ParseAccessToken(token); err == nil {
		t.Fatal("callback access token valid after logout")
	}

	// If the shared session cannot be recorded the sign-in fails as a whole:
	// no token in the response and no workspace cookie.
	ctx := context.Background()
	if _, err := g.Redis().Do(ctx, "CONFIG", "SET", "maxmemory-policy", "noeviction"); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Redis().Do(ctx, "CONFIG", "SET", "maxmemory", "1"); err != nil {
		t.Fatal(err)
	}
	failed := f.do(t, "POST", "/test/issue", nil, "")
	_, _ = g.Redis().Do(ctx, "CONFIG", "SET", "maxmemory", "0")
	if failed.body["success"] != false || strings.Contains(failed.raw, "eyJ") || failed.cookies[workspace.CookieName] != nil {
		t.Fatalf("failed workspace start still signed in: %s %v", failed.raw, failed.cookies)
	}
}

func TestOwnerSettingsEndpointsRequireAdminPasswordAndNeverReturnSecret(t *testing.T) {
	f := newFixture(t)
	res := f.do(t, "POST", "/test/issue", nil, "")
	data, _ := res.body["data"].(map[string]any)
	token, _ := data["token"].(string)
	if token == "" {
		t.Fatalf("issue: %s", res.raw)
	}
	auth := map[string]string{"Authorization": "Bearer " + token}
	if got := f.do(t, "GET", "/api/okwhip/auth/settings", nil, ""); got.body["success"] == true {
		t.Fatal("settings readable without a session")
	}
	got := f.do(t, "GET", "/api/okwhip/auth/settings", auth, "")
	view, _ := got.body["data"].(map[string]any)
	google, _ := view["google"].(map[string]any)
	if got.body["success"] != true || google["source"] != "none" || google["available"] != false || got.cookies == nil {
		t.Fatalf("fresh settings: %s", got.raw)
	}
	const secret = "synthetic-saved-secret"
	body := func(password string) string {
		raw, _ := json.Marshal(map[string]any{"google_enabled": true, "google_client_id": "123456789012-syntheticfixture0000000000000000.apps.googleusercontent.com",
			"google_client_secret": secret, "allowed_emails": []string{"@example.org"}, "password": password})
		return string(raw)
	}
	jsonAuth := map[string]string{"Authorization": "Bearer " + token, "Content-Type": "application/json", "Origin": f.base, "X-Okwhip-Login": "1"}
	if got := f.do(t, "POST", "/api/okwhip/auth/settings/save", jsonAuth, body("wrong-password")); got.body["success"] == true || got.body["msg"] == "仅管理员可以修改登录方式配置" {
		t.Fatalf("wrong password not refused by the password check: %s", got.raw)
	}
	for name, headers := range map[string]map[string]string{
		"form post":    {"Authorization": "Bearer " + token, "Content-Type": "application/x-www-form-urlencoded", "Origin": f.base, "X-Okwhip-Login": "1"},
		"other origin": {"Authorization": "Bearer " + token, "Content-Type": "application/json", "Origin": "https://evil.example", "X-Okwhip-Login": "1"},
		"no header":    {"Authorization": "Bearer " + token, "Content-Type": "application/json", "Origin": f.base},
	} {
		if got := f.do(t, "POST", "/api/okwhip/auth/settings/save", headers, body(ownerPassword)); got.body["success"] == true {
			t.Fatalf("settings saved from %s", name)
		}
	}
	saved := f.do(t, "POST", "/api/okwhip/auth/settings/save", jsonAuth, body(ownerPassword))
	if saved.body["success"] != true || strings.Contains(saved.raw, secret) || strings.Contains(saved.raw, "enc:v1") {
		t.Fatalf("save: %s", saved.raw)
	}
	read := f.do(t, "GET", "/api/okwhip/auth/settings", auth, "")
	if strings.Contains(read.raw, secret) || strings.Contains(read.raw, "enc:v1") || !strings.Contains(read.raw, `"has_secret":true`) || !strings.Contains(read.raw, `"available":true`) {
		t.Fatalf("read after save: %s", read.raw)
	}
	if read.raw == "" || !strings.Contains(read.raw, f.base+"/api/okwhip/auth/google/callback") {
		t.Fatal("callback URL for the owner to register missing")
	}
	methods := f.do(t, "GET", "/api/okwhip/auth/methods", nil, "")
	if !strings.Contains(methods.raw, `"google":true`) {
		t.Fatalf("login page does not offer the saved provider: %s", methods.raw)
	}

	// A readonly account cannot read or change the configuration.
	ctx := context.Background()
	if _, err := g.DB().Exec(ctx, `UPDATE account_role SET role_id=(SELECT role_id FROM role WHERE role_name='readonly') WHERE account_id=?`, f.account); err != nil {
		t.Fatal(err)
	}
	if got := f.do(t, "GET", "/api/okwhip/auth/settings", auth, ""); got.body["success"] == true {
		t.Fatal("non-admin read the settings")
	}
	if got := f.do(t, "POST", "/api/okwhip/auth/settings/save", jsonAuth, body(ownerPassword)); got.body["success"] == true {
		t.Fatal("non-admin changed the settings")
	}
}
