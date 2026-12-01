package rbac

// Okwhip modification, 2026-12-01: shared console / N2O admin password
// session, end to end through the real login and logout controllers, the
// file session storage, PostgreSQL accounts and Redis revocation.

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

	"billionmail-core/internal/consts"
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
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

const wsPassword = "synthetic-workspace-password"

type wsFixture struct {
	db      gdb.DB
	base    string
	storage gsession.Storage
	account int64
}

func newWorkspaceFixture(t *testing.T) *wsFixture {
	t.Helper()
	if os.Getenv("UM_TEST_POSTGRES") != "true" || os.Getenv("BM1_TEST_REDIS") != "true" {
		t.Skip("isolated PG (UM_TEST_POSTGRES) and Redis (BM1_TEST_REDIS) fixtures required")
	}
	ctx := context.Background()
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "production-v1")
	gredis.SetConfig(&gredis.Config{Address: "127.0.0.1:26389"})

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "core"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("DBPASS=synthetic-db-part\nREDISPASS=synthetic-redis-part\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	previousRoot := public.ROOT_PATH
	public.ROOT_PATH = filepath.Join(root, "core")
	t.Cleanup(func() { public.ROOT_PATH = previousRoot })

	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("ws_session_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	node.Namespace = schema
	if err := gdb.SetConfig(gdb.Config{"default": {node}}); err != nil {
		t.Fatal(err)
	}
	f := &wsFixture{db: g.DB()}
	t.Cleanup(func() {
		_ = f.db.Close(ctx)
		_, _ = admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`)
		_ = admin.Close(ctx)
	})
	for _, statement := range []string{
		`CREATE TABLE account(account_id BIGSERIAL PRIMARY KEY,username VARCHAR(64) UNIQUE NOT NULL,password VARCHAR(255) NOT NULL,email VARCHAR(255) NOT NULL DEFAULT '',status SMALLINT NOT NULL DEFAULT 1,language VARCHAR(16) NOT NULL DEFAULT '',last_login_time BIGINT NOT NULL DEFAULT 0,create_time BIGINT NOT NULL DEFAULT 0,update_time BIGINT NOT NULL DEFAULT 0)`,
		`CREATE TABLE role(role_id BIGSERIAL PRIMARY KEY,role_name VARCHAR(64) UNIQUE NOT NULL,description TEXT NOT NULL DEFAULT '',status SMALLINT NOT NULL DEFAULT 1,create_time BIGINT NOT NULL DEFAULT 0,update_time BIGINT NOT NULL DEFAULT 0)`,
		`CREATE TABLE account_role(account_id BIGINT NOT NULL,role_id BIGINT NOT NULL,PRIMARY KEY(account_id,role_id))`,
		`INSERT INTO role(role_name,status) VALUES ('admin',1)`,
	} {
		f.exec(t, statement)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte(wsPassword), bcrypt.MinCost)
	row, err := f.db.GetOne(ctx, `INSERT INTO account(username,password,status) VALUES ('synthetic-owner',?,1) RETURNING account_id`, string(hash))
	if err != nil {
		t.Fatal(err)
	}
	f.account = row["account_id"].Int64()
	f.exec(t, `INSERT INTO account_role(account_id,role_id) SELECT ?,role_id FROM role WHERE role_name='admin'`, f.account)

	s := g.Server(fmt.Sprintf("workspace-%d", time.Now().UnixNano()))
	if err := os.MkdirAll(filepath.Join(root, "session"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.storage = gsession.NewStorageFile(filepath.Join(root, "session"), time.Hour)
	s.SetSessionStorage(f.storage)
	s.SetSessionIdName(workspace.SessionName)
	s.SetAddr("127.0.0.1:0")
	s.SetDumpRouterMap(false)
	s.SetLogStdout(false)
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

func (f *wsFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.db.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal("fixture SQL failed: ", err)
	}
}

type wsResponse struct {
	status  int
	body    map[string]any
	raw     string
	cookies map[string]*http.Cookie
}

func (f *wsFixture) do(t *testing.T, method, path string, headers map[string]string, body string) wsResponse {
	t.Helper()
	req, err := http.NewRequest(method, f.base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Add(k, v)
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := wsResponse{status: resp.StatusCode, raw: string(raw), cookies: map[string]*http.Cookie{}}
	_ = json.Unmarshal(raw, &out.body)
	for _, cookie := range resp.Cookies() {
		out.cookies[cookie.Name] = cookie
	}
	return out
}

func (f *wsFixture) login(t *testing.T, cookie string) (sid, token string, res wsResponse) {
	t.Helper()
	headers := map[string]string{"Content-Type": "application/json"}
	if cookie != "" {
		headers["Cookie"] = cookie
	}
	res = f.do(t, "POST", "/api/login", headers, `{"username":"synthetic-owner","password":"`+wsPassword+`"}`)
	data, _ := res.body["data"].(map[string]any)
	if res.status != 200 || res.body["code"] != float64(0) || data == nil {
		t.Fatalf("login failed: %d %s", res.status, res.raw)
	}
	ws, session := res.cookies[workspace.CookieName], res.cookies[workspace.SessionName]
	if ws == nil || session == nil || ws.Value != session.Value {
		t.Fatalf("login did not set one shared session id: %v", res.cookies)
	}
	return ws.Value, data["token"].(string), res
}

func (f *wsFixture) inspect(t *testing.T, headers map[string]string) wsResponse {
	t.Helper()
	return f.do(t, "POST", workspace.InspectPath, headers, "")
}

func sidCookie(sid string) map[string]string {
	return map[string]string{"Cookie": workspace.SessionName + "=" + sid}
}

func (f *wsFixture) restore(t *testing.T, sid string) wsResponse {
	t.Helper()
	return f.do(t, "POST", workspace.RestorePath, map[string]string{"Cookie": workspace.SessionName + "=" + sid, "Origin": f.base, "Content-Type": "application/json", "X-Okwhip-Login": "1"}, "{}")
}

func (f *wsFixture) storedToken(t *testing.T, sid, key string) string {
	t.Helper()
	data, err := f.storage.GetSession(context.Background(), sid, time.Hour)
	if err != nil || data == nil {
		return ""
	}
	return g.NewVar(data.Get(key)).String()
}

// setStored rewrites one stored session value as the file storage does: the
// whole session is read and written back.
func (f *wsFixture) setStored(t *testing.T, sid, key, value string) {
	t.Helper()
	ctx := context.Background()
	data, err := f.storage.GetSession(ctx, sid, time.Hour)
	if err != nil || data == nil {
		t.Fatal("stored session unavailable")
	}
	data.Set(key, value)
	if err := f.storage.SetSession(ctx, sid, data, time.Hour); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceSessionEndToEnd(t *testing.T) {
	f := newWorkspaceFixture(t)

	// Session fixation: a planted id is replaced and never becomes a workspace session.
	planted := strings.Repeat("a", 64)
	sid, token, res := f.login(t, workspace.SessionName+"="+planted)
	ws := res.cookies[workspace.CookieName]
	if sid == planted || len(sid) != 64 || strings.Trim(sid, "0123456789abcdef") != "" {
		t.Fatalf("session id not regenerated with a strong id: %q", sid)
	}
	if !ws.HttpOnly || ws.SameSite != http.SameSiteLaxMode || ws.Path != "/" || ws.MaxAge != int(service.JWT().RefreshExpiry.Seconds()) {
		t.Fatalf("workspace cookie attributes: %+v", ws)
	}
	if strings.Contains(res.raw, wsPassword) {
		t.Fatal("password echoed")
	}
	if got := f.inspect(t, sidCookie(planted)); got.status != 401 {
		t.Fatalf("planted id authenticated: %d", got.status)
	}

	// Inspect returns only the account, never a token.
	got := f.inspect(t, sidCookie(sid))
	data, _ := got.body["data"].(map[string]any)
	if got.status != 200 || got.body["code"] != float64(0) || data["account_id"] != float64(f.account) || data["username"] != "synthetic-owner" || len(data) != 3 {
		t.Fatalf("inspect: %d %s", got.status, got.raw)
	}
	if strings.Contains(got.raw, token) || strings.Contains(got.raw, "eyJ") {
		t.Fatal("inspect disclosed a token")
	}

	// Malformed, duplicate, header-borne and browser requests are refused.
	refusals := []struct {
		name    string
		headers map[string]string
		status  int
	}{
		{"no cookie", nil, 401},
		{"browser origin", map[string]string{"Cookie": workspace.SessionName + "=" + sid, "Origin": "https://evil.example"}, 403},
		{"fetch metadata", map[string]string{"Cookie": workspace.SessionName + "=" + sid, "Sec-Fetch-Site": "cross-site"}, 403},
		{"duplicate cookie", map[string]string{"Cookie": workspace.SessionName + "=" + sid + "; " + workspace.SessionName + "=" + sid}, 401},
		{"header session", map[string]string{workspace.SessionName: sid}, 401},
		{"short id", sidCookie(sid[:32]), 401},
		{"upper-case id", sidCookie(strings.ToUpper(sid)), 401},
		{"parent cookie only", map[string]string{"Cookie": workspace.CookieName + "=" + sid}, 401},
	}
	for _, r := range refusals {
		if got := f.inspect(t, r.headers); got.status != r.status || got.body["data"] != nil {
			t.Fatalf("%s: got %d want %d", r.name, got.status, r.status)
		}
	}

	// Only an access token stored by the login counts: refresh and API tokens do not.
	access := f.storedToken(t, sid, "SignedToken")
	refresh := f.storedToken(t, sid, "RefreshToken")
	if access != token || refresh == "" {
		t.Fatal("login did not store both tokens in the session")
	}
	apiToken, _, _ := service.JWT().GenerateApiToken(f.account, "synthetic-owner", []string{"admin"})
	for name, value := range map[string]string{"refresh": refresh, "api": apiToken} {
		f.setStored(t, sid, "SignedToken", value)
		if got := f.inspect(t, sidCookie(sid)); got.status != 401 {
			t.Fatalf("%s token accepted as workspace access: %d", name, got.status)
		}
	}
	// An expired access token is refused; restore recovers from the refresh token.
	expired := jwt.NewWithClaims(jwt.SigningMethodHS256, &service.JWTCustomClaims{AccountId: f.account, Username: "synthetic-owner", RegisteredClaims: jwt.RegisteredClaims{
		Subject: "access_token", ID: "expired-synthetic", ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Minute)), IssuedAt: jwt.NewNumericDate(time.Now().Add(-time.Hour))}})
	expiredToken, _ := expired.SignedString([]byte(service.JWT().Secret))
	f.setStored(t, sid, "SignedToken", expiredToken)
	if got := f.inspect(t, sidCookie(sid)); got.status != 401 {
		t.Fatalf("expired access accepted: %d", got.status)
	}

	// Restore: same-origin JSON only, rotates and revokes the old refresh token.
	for name, headers := range map[string]map[string]string{
		"no origin":    {"Cookie": workspace.SessionName + "=" + sid, "Content-Type": "application/json", "X-Okwhip-Login": "1"},
		"other origin": {"Cookie": workspace.SessionName + "=" + sid, "Origin": "https://evil.example", "Content-Type": "application/json", "X-Okwhip-Login": "1"},
		"form post":    {"Cookie": workspace.SessionName + "=" + sid, "Origin": f.base, "Content-Type": "application/x-www-form-urlencoded", "X-Okwhip-Login": "1"},
		"no header":    {"Cookie": workspace.SessionName + "=" + sid, "Origin": f.base, "Content-Type": "application/json"},
	} {
		if got := f.do(t, "POST", workspace.RestorePath, headers, "{}"); got.status != 403 {
			t.Fatalf("restore %s: %d", name, got.status)
		}
	}
	restored := f.restore(t, sid)
	rdata, _ := restored.body["data"].(map[string]any)
	if restored.status != 200 || rdata["token"] == "" || rdata["refreshToken"] == "" || rdata["accountInfo"].(map[string]any)["id"] != float64(f.account) {
		t.Fatalf("restore: %d %s", restored.status, restored.raw)
	}
	if c := restored.cookies[workspace.CookieName]; c == nil || c.Value != sid || c.MaxAge <= 0 {
		t.Fatal("restore did not renew the workspace cookie")
	}
	if got := f.inspect(t, sidCookie(sid)); got.status != 200 {
		t.Fatalf("inspect after restore: %d", got.status)
	}
	if _, err := service.JWT().ParseRefreshToken(refresh); err == nil {
		t.Fatal("old refresh token still valid after rotation")
	}
	newToken := rdata["token"].(string)

	// Disabled account and lost admin role end the session; recovery restores it.
	f.exec(t, `UPDATE account SET status=0 WHERE account_id=?`, f.account)
	if got := f.inspect(t, sidCookie(sid)); got.status != 401 {
		t.Fatal("disabled account inspected")
	}
	if got := f.restore(t, sid); got.status != 401 {
		t.Fatal("disabled account restored")
	}
	f.exec(t, `UPDATE account SET status=1 WHERE account_id=?`, f.account)
	f.exec(t, `DELETE FROM account_role WHERE account_id=?`, f.account)
	if got := f.inspect(t, sidCookie(sid)); got.status != 401 {
		t.Fatal("non-admin account inspected")
	}
	f.exec(t, `INSERT INTO account_role(account_id,role_id) SELECT ?,role_id FROM role WHERE role_name='admin'`, f.account)

	// Storage failure is 503, never a pass.
	f.exec(t, `ALTER TABLE account_role RENAME TO account_role_moved`)
	if got := f.inspect(t, sidCookie(sid)); got.status != 503 {
		t.Fatalf("storage failure: %d", got.status)
	}
	f.exec(t, `ALTER TABLE account_role_moved RENAME TO account_role`)

	// A revocation write failure fails closed: 503 and the session stays.
	ctx := context.Background()
	if _, err := g.Redis().Do(ctx, "CONFIG", "SET", "maxmemory-policy", "noeviction"); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Redis().Do(ctx, "CONFIG", "SET", "maxmemory", "1"); err != nil {
		t.Fatal(err)
	}
	failed := f.do(t, "POST", workspace.LogoutPath, sidCookie(sid), "")
	_, _ = g.Redis().Do(ctx, "CONFIG", "SET", "maxmemory", "0")
	if failed.status != 503 || failed.body["success"] != false || failed.cookies[workspace.CookieName] != nil {
		t.Fatalf("logout with failed revocation: %d %s", failed.status, failed.raw)
	}
	if got := f.inspect(t, sidCookie(sid)); got.status != 200 {
		t.Fatalf("failed logout destroyed the session without revoking: %d", got.status)
	}

	// Server logout from the N2O admin revokes both tokens and the session.
	storedRefresh := f.storedToken(t, sid, "RefreshToken")
	if got := f.do(t, "POST", workspace.LogoutPath, map[string]string{"Cookie": workspace.SessionName + "=" + sid, "Origin": f.base}, ""); got.status != 403 {
		t.Fatal("browser-origin logout accepted")
	}
	out := f.do(t, "POST", workspace.LogoutPath, sidCookie(sid), "")
	if out.status != 200 || out.cookies[workspace.CookieName] == nil || out.cookies[workspace.CookieName].MaxAge >= 0 {
		t.Fatalf("workspace logout: %d %v", out.status, out.cookies)
	}
	if got := f.inspect(t, sidCookie(sid)); got.status != 401 {
		t.Fatal("session survived workspace logout")
	}
	if got := f.restore(t, sid); got.status != 401 {
		t.Fatal("restore after workspace logout")
	}
	if _, err := service.JWT().ParseAccessToken(newToken); err == nil {
		t.Fatal("access token valid after workspace logout")
	}
	if _, err := service.JWT().ParseRefreshToken(storedRefresh); err == nil {
		t.Fatal("refresh token valid after workspace logout")
	}

	// The console's own logout ends the shared session the same way.
	sid2, token2, _ := f.login(t, "")
	if sid2 == sid {
		t.Fatal("new login reused the old id")
	}
	refresh2 := f.storedToken(t, sid2, "RefreshToken")
	out = f.do(t, "POST", "/api/logout", map[string]string{"Cookie": workspace.SessionName + "=" + sid2, "Authorization": "Bearer " + token2, "Content-Type": "application/json"}, "{}")
	if out.status != 200 || out.cookies[workspace.CookieName] == nil || out.cookies[workspace.CookieName].MaxAge >= 0 {
		t.Fatalf("console logout: %d %s", out.status, out.raw)
	}
	if got := f.inspect(t, sidCookie(sid2)); got.status != 401 {
		t.Fatal("session survived console logout")
	}
	if _, err := service.JWT().ParseRefreshToken(refresh2); err == nil {
		t.Fatal("refresh token valid after console logout")
	}

	// Outside the production profile the routes do not exist and login sets no cookie.
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "")
	if got := f.inspect(t, sidCookie(sid2)); got.status != 404 {
		t.Fatalf("mode off inspect: %d", got.status)
	}
	res = f.do(t, "POST", "/api/login", map[string]string{"Content-Type": "application/json"}, `{"username":"synthetic-owner","password":"`+wsPassword+`"}`)
	if res.status != 200 || res.cookies[workspace.CookieName] != nil {
		t.Fatal("legacy mode set the workspace cookie")
	}
	_ = consts.JWT_BLACK_LIST_KEY_PREFIX
}

func TestWorkspaceSafePathAndCookieDomain(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "production-v1")
	if workspace.EffectiveSafePath("/random-suffix") != "" {
		t.Fatal("production keeps the safe path")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "")
	if workspace.EffectiveSafePath("/random-suffix") != "random-suffix" {
		t.Fatal("local profile lost its safe path")
	}
}

// Concurrent restores of one session yield exactly one new pair, and a logout
// racing a restore never leaves a valid token or a live session behind.
func TestWorkspaceSessionConcurrency(t *testing.T) {
	f := newWorkspaceFixture(t)
	sid, _, _ := f.login(t, "")
	const n = 8
	results := make(chan wsResponse, n)
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		go func() {
			<-start
			results <- f.restore(t, sid)
		}()
	}
	close(start)
	var winners []string
	for i := 0; i < n; i++ {
		res := <-results
		switch res.status {
		case 200:
			winners = append(winners, res.body["data"].(map[string]any)["token"].(string))
		case 401:
		default:
			t.Fatalf("concurrent restore: %d %s", res.status, res.raw)
		}
	}
	if len(winners) != 1 {
		t.Fatalf("concurrent restores issued %d token pairs, want 1", len(winners))
	}
	if got := f.do(t, "POST", workspace.LogoutPath, sidCookie(sid), ""); got.status != 200 {
		t.Fatalf("logout: %d", got.status)
	}
	if _, err := service.JWT().ParseAccessToken(winners[0]); err == nil {
		t.Fatal("restored token survived logout")
	}

	for i := 0; i < 15; i++ {
		sid, token, _ := f.login(t, "")
		restored, logout := make(chan wsResponse, 1), make(chan wsResponse, 1)
		go func() { restored <- f.restore(t, sid) }()
		go func() { logout <- f.do(t, "POST", workspace.LogoutPath, sidCookie(sid), "") }()
		r, l := <-restored, <-logout
		if l.status != 200 {
			t.Fatalf("round %d logout: %d %s", i, l.status, l.raw)
		}
		tokens := []string{token}
		if r.status == 200 {
			data := r.body["data"].(map[string]any)
			tokens = append(tokens, data["token"].(string))
			if _, err := service.JWT().ParseRefreshToken(data["refreshToken"].(string)); err == nil {
				t.Fatalf("round %d: restored refresh token survived logout", i)
			}
		} else if r.status != 401 {
			t.Fatalf("round %d restore: %d %s", i, r.status, r.raw)
		}
		for _, tok := range tokens {
			if _, err := service.JWT().ParseAccessToken(tok); err == nil {
				t.Fatalf("round %d: access token survived a racing logout", i)
			}
		}
		if got := f.inspect(t, sidCookie(sid)); got.status != 401 {
			t.Fatalf("round %d: session live after racing logout", i)
		}
		if got := f.restore(t, sid); got.status != 401 {
			t.Fatalf("round %d: session restorable after racing logout", i)
		}
	}
}

// A logout that runs while a restore is paused after issuing (before or after
// recording, or after its final check) still leaves no valid token and no
// live session, even when the restore writes its session back afterwards.
func TestWorkspaceLogoutDuringRestore(t *testing.T) {
	f := newWorkspaceFixture(t)
	t.Cleanup(func() { workspace.RestoreHook = nil })
	for _, stage := range []string{"issued", "recorded", "checked"} {
		sid, token, _ := f.login(t, "")
		paused, release := make(chan struct{}), make(chan struct{})
		workspace.RestoreHook = func(at string) {
			if at == stage {
				close(paused)
				<-release
			}
		}
		restored := make(chan wsResponse, 1)
		go func() { restored <- f.restore(t, sid) }()
		<-paused
		if got := f.do(t, "POST", workspace.LogoutPath, sidCookie(sid), ""); got.status != 200 {
			t.Fatalf("%s: logout %d", stage, got.status)
		}
		close(release)
		r := <-restored
		workspace.RestoreHook = nil
		tokens := []string{token}
		if r.status == 200 {
			data := r.body["data"].(map[string]any)
			tokens = append(tokens, data["token"].(string), data["refreshToken"].(string))
		} else if r.status != 401 {
			t.Fatalf("%s: restore %d %s", stage, r.status, r.raw)
		}
		for _, tok := range tokens {
			if _, err := service.JWT().ParseToken(tok); err == nil {
				t.Fatalf("%s: a token survived the logout", stage)
			}
		}
		if got := f.inspect(t, sidCookie(sid)); got.status != 401 {
			t.Fatalf("%s: session live after logout", stage)
		}
		if got := f.restore(t, sid); got.status != 401 {
			t.Fatalf("%s: session restorable after logout", stage)
		}
	}
}

func (f *wsFixture) legacyRefresh(t *testing.T, refresh string) wsResponse {
	t.Helper()
	return f.do(t, "POST", "/api/refresh-token", map[string]string{"Content-Type": "application/json"}, `{"refreshToken":"`+refresh+`"}`)
}

func refreshed(res wsResponse) (access, refresh string, ok bool) {
	data, _ := res.body["data"].(map[string]any)
	if res.status != 200 || res.body["code"] != float64(0) || data == nil {
		return "", "", false
	}
	access, _ = data["token"].(string)
	refresh, _ = data["refreshToken"].(string)
	return access, refresh, access != "" && refresh != ""
}

// The original /api/refresh-token endpoint cannot bypass the workspace gate:
// a workspace refresh token is consumed once, its new pair stays bound to the
// session (so logout revokes it), and it is refused after logout. A foreign
// valid access token written into SignedToken, or a stale session snapshot
// written back after logout, never revives the session.
func TestWorkspaceLegacyPaths(t *testing.T) {
	f := newWorkspaceFixture(t)

	// Concurrent legacy refreshes of one workspace refresh token: one winner.
	sid, _, _ := f.login(t, "")
	refresh := f.storedToken(t, sid, "RefreshToken")
	const n = 6
	results := make(chan wsResponse, n)
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		go func() { <-start; results <- f.legacyRefresh(t, refresh) }()
	}
	close(start)
	var pairs [][2]string
	for i := 0; i < n; i++ {
		if a, r, ok := refreshed(<-results); ok {
			pairs = append(pairs, [2]string{a, r})
		}
	}
	if len(pairs) != 1 {
		t.Fatalf("legacy refresh issued %d pairs from one workspace refresh token, want 1", len(pairs))
	}
	// The new pair is recorded under the same session: logout revokes it.
	if got := f.do(t, "POST", workspace.LogoutPath, sidCookie(sid), ""); got.status != 200 {
		t.Fatalf("logout: %d", got.status)
	}
	for _, tok := range pairs[0] {
		if _, err := service.JWT().ParseToken(tok); err == nil {
			t.Fatal("a legacy-refreshed token survived workspace logout")
		}
	}
	// Refusal after logout, even for a refresh token never used before.
	sid, _, _ = f.login(t, "")
	refresh = f.storedToken(t, sid, "RefreshToken")
	if got := f.do(t, "POST", workspace.LogoutPath, sidCookie(sid), ""); got.status != 200 {
		t.Fatalf("logout: %d", got.status)
	}
	if _, _, ok := refreshed(f.legacyRefresh(t, refresh)); ok {
		t.Fatal("legacy refresh succeeded after workspace logout")
	}

	// Legacy refresh racing logout leaves no valid token.
	for i := 0; i < 15; i++ {
		sid, token, _ := f.login(t, "")
		refresh := f.storedToken(t, sid, "RefreshToken")
		got, out := make(chan wsResponse, 1), make(chan wsResponse, 1)
		go func() { got <- f.legacyRefresh(t, refresh) }()
		go func() { out <- f.do(t, "POST", workspace.LogoutPath, sidCookie(sid), "") }()
		r, l := <-got, <-out
		if l.status != 200 {
			t.Fatalf("round %d logout: %d", i, l.status)
		}
		tokens := []string{token, refresh}
		if a, rt, ok := refreshed(r); ok {
			tokens = append(tokens, a, rt)
		}
		for _, tok := range tokens {
			if _, err := service.JWT().ParseToken(tok); err == nil {
				t.Fatalf("round %d: a token survived logout racing a legacy refresh", i)
			}
		}
	}

	// A foreign valid access token (from another login) stored as
	// SignedToken, as the original JWT middleware may do, is not this
	// session's token.
	sid, _, _ = f.login(t, "")
	_, foreign, _ := f.login(t, "")
	f.setStored(t, sid, "SignedToken", foreign)
	if got := f.inspect(t, sidCookie(sid)); got.status != 401 {
		t.Fatalf("foreign SignedToken accepted by inspect: %d", got.status)
	}
	// A legacy-refreshed access token of this same session is accepted.
	a, rt, ok := refreshed(f.legacyRefresh(t, f.storedToken(t, sid, "RefreshToken")))
	if !ok {
		t.Fatal("legacy refresh of a live workspace session failed")
	}
	f.setStored(t, sid, "SignedToken", a)
	if got := f.inspect(t, sidCookie(sid)); got.status != 200 {
		t.Fatalf("own refreshed token refused by inspect: %d %s", got.status, got.raw)
	}

	// A stale snapshot written back after logout (as a concurrent request's
	// HTTP Close would) cannot revive the session: the ended mark decides.
	snapshot, err := f.storage.GetSession(context.Background(), sid, time.Hour)
	if err != nil || snapshot == nil {
		t.Fatal("snapshot unavailable")
	}
	snapshot.Set("RefreshToken", rt)
	if got := f.do(t, "POST", workspace.LogoutPath, sidCookie(sid), ""); got.status != 200 {
		t.Fatalf("logout: %d", got.status)
	}
	if err := f.storage.SetSession(context.Background(), sid, snapshot, time.Hour); err != nil {
		t.Fatal(err)
	}
	if got := f.inspect(t, sidCookie(sid)); got.status != 401 {
		t.Fatalf("stale snapshot revived inspect: %d", got.status)
	}
	if got := f.restore(t, sid); got.status != 401 {
		t.Fatalf("stale snapshot revived restore: %d", got.status)
	}
	if _, _, ok := refreshed(f.legacyRefresh(t, rt)); ok {
		t.Fatal("stale snapshot refresh token usable after logout")
	}
}

// A logout that lands after a legacy refresh recorded its new pair, but
// before that refresh finishes, still revokes the pair.
func TestWorkspaceLogoutDuringLegacyRefresh(t *testing.T) {
	f := newWorkspaceFixture(t)
	t.Cleanup(func() { workspace.RestoreHook = nil })
	sid, token, _ := f.login(t, "")
	refresh := f.storedToken(t, sid, "RefreshToken")
	paused, release := make(chan struct{}), make(chan struct{})
	workspace.RestoreHook = func(at string) {
		if at == "refresh-recorded" {
			close(paused)
			<-release
		}
	}
	got := make(chan wsResponse, 1)
	go func() { got <- f.legacyRefresh(t, refresh) }()
	<-paused
	if l := f.do(t, "POST", workspace.LogoutPath, sidCookie(sid), ""); l.status != 200 {
		t.Fatalf("logout: %d", l.status)
	}
	close(release)
	r := <-got
	workspace.RestoreHook = nil
	tokens := []string{token, refresh}
	if a, rt, ok := refreshed(r); ok {
		tokens = append(tokens, a, rt)
	}
	for _, tok := range tokens {
		if _, err := service.JWT().ParseToken(tok); err == nil {
			t.Fatal("a token survived logout during a legacy refresh")
		}
	}
}

// Production refuses a refresh token that has no workspace session mapping
// (never mapped or evicted), and a storage failure while finishing a legacy
// refresh answers 503 and revokes the undelivered pair.
func TestWorkspaceLegacyRefreshStrict(t *testing.T) {
	f := newWorkspaceFixture(t)
	ctx := context.Background()
	t.Cleanup(func() { workspace.RestoreHook = nil })

	// Evicted mapping: refused, not unbound.
	sid, _, _ := f.login(t, "")
	refresh := f.storedToken(t, sid, "RefreshToken")
	claims, err := service.JWT().ParseRefreshToken(refresh)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.Redis().Do(ctx, "DEL", "OKWHIP_WORKSPACE_REFRESH:"+claims.ID); err != nil {
		t.Fatal(err)
	}
	if res := f.legacyRefresh(t, refresh); res.body["success"] != false {
		t.Fatal("refresh without a session mapping was accepted")
	}
	// A refresh token never bound to a workspace session: refused.
	foreign, err := service.JWT().GenerateRefreshToken(claims.AccountId, claims.Username)
	if err != nil {
		t.Fatal(err)
	}
	if res := f.legacyRefresh(t, foreign); res.body["success"] != false {
		t.Fatal("unbound refresh token was accepted in production")
	}

	// Storage failure while consuming: 503.
	sid, _, _ = f.login(t, "")
	refresh = f.storedToken(t, sid, "RefreshToken")
	if _, err := g.Redis().Do(ctx, "CONFIG", "SET", "maxmemory-policy", "noeviction"); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Redis().Do(ctx, "CONFIG", "SET", "maxmemory", "1"); err != nil {
		t.Fatal(err)
	}
	res := f.legacyRefresh(t, refresh)
	_, _ = g.Redis().Do(ctx, "CONFIG", "SET", "maxmemory", "0")
	if res.status != 503 || res.body["code"] != float64(503) {
		t.Fatalf("refresh with storage down: %d %s", res.status, res.raw)
	}

	// Recording failure after issuing: 503, and both new tokens revoked.
	sid, _, _ = f.login(t, "")
	refresh = f.storedToken(t, sid, "RefreshToken")
	workspace.RestoreHook = func(at string) {
		if at == "refresh-issued" {
			// Break the issued set so recording the new pair fails.
			_, _ = g.Redis().Do(ctx, "SET", "OKWHIP_WORKSPACE_ISSUED:"+sid, "broken")
		}
	}
	before, _ := g.Redis().Do(ctx, "KEYS", "JWT_BLACK_LIST:*")
	res = f.legacyRefresh(t, refresh)
	workspace.RestoreHook = nil
	after, _ := g.Redis().Do(ctx, "KEYS", "JWT_BLACK_LIST:*")
	if res.status != 503 || res.body["code"] != float64(503) || strings.Contains(res.raw, "eyJ") {
		t.Fatalf("refresh with failed recording: %d %s", res.status, res.raw)
	}
	// One for the consumed refresh token, two for the revoked new pair.
	if got := len(after.Strings()) - len(before.Strings()); got != 3 {
		t.Fatalf("revocations after failed recording: %d, want 3", got)
	}
}

// Another tab restored (rotating the Bearer token), so this tab's original
// /api/logout is stopped by the JWT middleware before it can end the session.
// The console then signs out with the session cookie alone: the session ends,
// every token is revoked and auto-restore cannot sign it back in.
func TestWorkspaceConsoleLogoutWithStaleBearer(t *testing.T) {
	f := newWorkspaceFixture(t)
	sid, stale, _ := f.login(t, "")
	r := f.restore(t, sid)
	if r.status != 200 {
		t.Fatalf("restore: %d %s", r.status, r.raw)
	}
	fresh := r.body["data"].(map[string]any)["token"].(string)
	old := f.do(t, "POST", "/api/logout", map[string]string{"Authorization": "Bearer " + stale, "Cookie": workspace.SessionName + "=" + sid, "Content-Type": "application/json"}, "{}")
	if old.body["code"] == float64(0) {
		t.Fatalf("stale Bearer logout unexpectedly passed: %s", old.raw)
	}
	console := map[string]string{"Cookie": workspace.SessionName + "=" + sid, "Origin": f.base, "Content-Type": "application/json", "X-Okwhip-Login": "1"}
	for name, h := range map[string]map[string]string{
		"foreign origin":  {"Cookie": console["Cookie"], "Origin": "https://evil.example", "Content-Type": "application/json", "X-Okwhip-Login": "1"},
		"no login header": {"Cookie": console["Cookie"], "Origin": f.base, "Content-Type": "application/json"},
		"cross-site":      {"Cookie": console["Cookie"], "Origin": f.base, "Content-Type": "application/json", "X-Okwhip-Login": "1", "Sec-Fetch-Site": "cross-site"},
	} {
		if got := f.do(t, "POST", workspace.LogoutPath, h, "{}"); got.status != 403 {
			t.Fatalf("%s: console logout %d", name, got.status)
		}
	}
	if got := f.inspect(t, sidCookie(sid)); got.status != 200 {
		t.Fatalf("refused logouts ended the session: %d", got.status)
	}
	out := f.do(t, "POST", workspace.LogoutPath, console, "{}")
	if out.status != 200 || out.body["data"].(map[string]any)["logged_out"] != true {
		t.Fatalf("console logout: %d %s", out.status, out.raw)
	}
	if c := out.cookies[workspace.CookieName]; c == nil || c.MaxAge >= 0 {
		t.Fatalf("console logout did not clear the shared cookie: %v", out.cookies)
	}
	for _, tok := range []string{stale, fresh} {
		if _, err := service.JWT().ParseToken(tok); err == nil {
			t.Fatal("a token survived console logout")
		}
	}
	if got := f.restore(t, sid); got.status != 401 {
		t.Fatalf("auto-restore signed back in after logout: %d", got.status)
	}
	if got := f.inspect(t, sidCookie(sid)); got.status != 401 {
		t.Fatalf("session live after console logout: %d", got.status)
	}
}
