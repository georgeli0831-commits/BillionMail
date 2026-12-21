package middleware

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

// Okwhip modification, 2026-11-30: OAuth code/state, Access assertions and
// single-use sign-in tickets never reach the real framework access log.
func TestAuthSecretsNeverReachAccessLog(t *testing.T) {
	logDir, staticDir := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("spa"), 0600); err != nil {
		t.Fatal(err)
	}
	server := g.Server(fmt.Sprintf("auth-privacy-%d", time.Now().UnixNano()))
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	server.SetLogPath(logDir)
	server.SetLogStdout(false)
	server.SetAccessLogEnabled(true)
	server.SetServerRoot(staticDir)
	server.SetFileServerEnabled(true)
	server.Use(UnsubscribePrivacy)
	server.BindHookHandler("/*", ghttp.HookAfterServe, RedactUnsubscribeRequest)
	var code, state string
	server.BindHandler("/api/okwhip/auth/google/callback", func(r *ghttp.Request) {
		code, state = r.URL.Query().Get("code"), r.URL.Query().Get("state")
		r.Response.Write("ok")
	})
	server.BindHandler("/login", func(r *ghttp.Request) { r.Response.Write("spa") })
	server.BindHandler("/settings/account-security", func(r *ghttp.Request) { r.Response.Write("spa") })
	server.BindHandler("/api/okwhip/auth/cf/login", func(r *ghttp.Request) { r.Response.Write("ok") })
	var verify string
	server.BindHandler("/api/okwhip/whatsapp/webhook", func(r *ghttp.Request) {
		verify = r.URL.Query().Get("hub.verify_token")
		r.Response.Write("1")
	})
	const schedulePath = "/api/okwhip/v1/sourcing/batches/mail_amanda_schedule"
	server.BindHandler(schedulePath, func(r *ghttp.Request) { r.Response.Write("ok") })
	server.BindHandler("/normal", func(r *ghttp.Request) { r.Response.Write("normal") })
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	defer server.Shutdown()
	origin := fmt.Sprintf("http://127.0.0.1:%d", server.GetListenedPort())
	for _, path := range []string{
		"/api/okwhip/auth/google/callback?code=private-oauth-code&state=private-oauth-state",
		"/login?sso=private-sso-ticket",
		"/settings/account-security?bind_ticket=private-bind-ticket",
		"/api/okwhip/auth/cf/login",
		"/api/okwhip/whatsapp/webhook?hub.mode=subscribe&hub.verify_token=private-verify-token&hub.challenge=1",
		schedulePath + "?ignored=private-schedule-query",
		"/normal?keep=visible",
	} {
		req, _ := http.NewRequest("GET", origin+path, nil)
		if strings.HasPrefix(path, schedulePath) {
			req, _ = http.NewRequest("POST", origin+path, strings.NewReader(`{"draft":{"body":"private-schedule-body"}}`))
			req.Header.Set("Content-Type", "application/json")
		}
		if !strings.HasPrefix(path, "/normal") {
			req.Header.Set("Referer", "https://accounts.example.invalid/?code=private-referer-code")
			req.Header.Set("Cf-Access-Jwt-Assertion", "private-access-assertion")
		}
		res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		res.Body.Close()
	}
	if code != "private-oauth-code" || state != "private-oauth-state" || verify != "private-verify-token" {
		t.Fatal("redaction ran before the handler read its parameters")
	}
	var contents string
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		files, _ := filepath.Glob(filepath.Join(logDir, "*"))
		var all strings.Builder
		for _, file := range files {
			data, _ := os.ReadFile(file)
			all.Write(data)
		}
		if contents = all.String(); strings.Contains(contents, "/normal?keep=visible") {
			break
		}
	}
	if !strings.Contains(contents, "/api/okwhip/auth/google/callback") || !strings.Contains(contents, "/login") || !strings.Contains(contents, schedulePath) {
		t.Fatal("missing access log lines", contents)
	}
	for _, private := range []string{"private-oauth-code", "private-oauth-state", "private-sso-ticket", "private-bind-ticket", "private-referer-code", "private-access-assertion", "private-verify-token", "private-schedule-query", "private-schedule-body"} {
		if strings.Contains(contents, private) {
			t.Fatal("access log leaked", private, contents)
		}
	}
}
