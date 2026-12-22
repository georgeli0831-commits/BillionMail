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

	"billionmail-core/internal/service/okwhip/abtracking"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

// This uses the real framework access logger, including static-file requests.
func TestUnsubscribePrivacyFrameworkAccessLog(t *testing.T) {
	logDir := t.TempDir()
	staticDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(staticDir, "unsubscribe.html"), []byte("legacy confirmation"), 0600); err != nil {
		t.Fatal(err)
	}
	server := g.Server(fmt.Sprintf("u2-privacy-%d", time.Now().UnixNano()))
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	server.SetLogPath(logDir)
	server.SetLogStdout(false)
	server.SetAccessLogEnabled(true)
	server.SetErrorLogEnabled(true)
	server.SetServerRoot(staticDir)
	server.SetFileServerEnabled(true)
	trusted, err := ParseTrustedProxies("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	server.Use(TrustedProxy(trusted))
	server.Use(UnsubscribePrivacy)
	server.BindHookHandler("/*", ghttp.HookAfterServe, RedactUnsubscribeRequest)
	server.BindHandler("/api/okwhip/unsubscribe", func(r *ghttp.Request) {
		if r.URL.Query().Get("token") != "opaque-private-token" {
			t.Error("privacy hook altered token before consumption")
		}
		r.Response.Write("confirmed")
	})
	const testIP = "192.0.2.101"
	const testUA = "private-user-agent-email@example.invalid"
	server.BindHandler(abtracking.PublicPath, func(r *ghttp.Request) {
		if r.Header.Get("X-Forwarded-For") != testIP || r.UserAgent() != testUA ||
			(r.URL.Query().Get("token") != "private-ab-token" && r.URL.Query().Get("m") != "private-amanda-token") {
			t.Error("tracking inputs masked before request finished")
		}
		r.Response.Write("accepted")
	})
	server.BindHandler("/normal", func(r *ghttp.Request) { r.Response.Write("normal") })
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	defer server.Shutdown()
	origin := fmt.Sprintf("http://127.0.0.1:%d", server.GetListenedPort())
	for _, request := range []struct{ method, path string }{
		{"GET", "/api/okwhip/unsubscribe?token=opaque-private-token&email=private%40example.invalid"},
		{"GET", "/unsubscribe.html?jwt=legacy-private-token&email=private%40example.invalid"},
		{"GET", abtracking.PublicPath + "?token=private-ab-token"},
		{"GET", abtracking.PublicPath + "?m=private-amanda-token"},
		{"HEAD", abtracking.PublicPath + "?m=private-amanda-token"},
		{"GET", "/normal?keep=visible"},
	} {
		req, err := http.NewRequest(request.method, origin+request.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Referer", "https://example.invalid/?token=private-referer-token")
		req.Header.Set("User-Agent", testUA)
		req.Header.Set("Cf-Connecting-IP", testIP)
		response, err := (&http.Client{Timeout: time.Second * 5}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.Copy(io.Discard, response.Body)
		response.Body.Close()
		if err != nil || response.StatusCode != 200 {
			t.Fatal(response.StatusCode, err)
		}
	}
	var contents string
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		files, _ := filepath.Glob(filepath.Join(logDir, "*"))
		var all strings.Builder
		for _, file := range files {
			data, _ := os.ReadFile(file)
			all.Write(data)
		}
		contents = all.String()
		if strings.Contains(contents, "/normal?keep=visible") {
			break
		}
		time.Sleep(time.Millisecond * 10)
	}
	var unsubLines []string
	var trackingLines int
	var normalIP bool
	for _, line := range strings.Split(contents, "\n") {
		if strings.Contains(line, "/api/okwhip/unsubscribe") || strings.Contains(line, "/unsubscribe.html") {
			unsubLines = append(unsubLines, line)
		}
		if strings.Contains(line, abtracking.PublicPath) {
			trackingLines++
			if !strings.Contains(line, "public-ab-tracking") || !strings.Contains(line, "0.0.0.0") ||
				strings.Contains(line, "private-") || strings.Contains(line, testIP) {
				t.Fatal("tracking request was not safely logged", line)
			}
		}
		if strings.Contains(line, "/normal?keep=visible") {
			normalIP = strings.Contains(line, testIP)
		}
	}
	if trackingLines != 3 || !normalIP {
		t.Fatal("tracking logs missing or normal IP handling changed", contents)
	}
	if len(unsubLines) != 2 {
		t.Fatal("missing real unsubscribe access log lines", contents)
	}
	for _, line := range unsubLines {
		for _, private := range []string{"opaque-private-token", "legacy-private-token", "private@example.invalid", "private%40example.invalid", "private-referer-token", "private-user-agent"} {
			if strings.Contains(line, private) {
				t.Fatal("framework access log leaked private value", line)
			}
		}
		if !strings.Contains(line, `200 "GET`) || !strings.Contains(line, "127.0.0.1") || !strings.Contains(line, "public-unsubscribe") {
			t.Fatal("access metadata lost", line)
		}
	}
	if !strings.Contains(contents, "/normal?keep=visible") || !strings.Contains(contents, "private-user-agent-email@example.invalid") {
		t.Fatal("unrelated request logging changed", contents)
	}
}

func TestPublicUnsubscribeBypassesConsoleGuardsWithoutFlags(t *testing.T) {
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_U2_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(flag, "false")
	}
	server := g.Server(fmt.Sprintf("u2-public-guards-%d", time.Now().UnixNano()))
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	server.Use(IPWhitelist)
	// The production safe-path hook uses this exact shared exemption before it
	// reads a console session. No login or safe-path cookie is supplied below.
	server.BindHookHandler("/*", ghttp.HookBeforeServe, func(r *ghttp.Request) {
		if !IsPublicUnsubscribeRequest(r.Method, r.URL.Path) {
			r.Response.WriteStatus(404)
			r.ExitAll()
		}
	})
	server.BindHandler("/api/okwhip/unsubscribe", func(r *ghttp.Request) { r.Response.Write("accepted") })
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	defer server.Shutdown()
	origin := fmt.Sprintf("http://127.0.0.1:%d", server.GetListenedPort())
	for _, method := range []string{"GET", "POST", "PUT"} {
		req, err := http.NewRequest(method, origin+"/api/okwhip/unsubscribe", strings.NewReader("List-Unsubscribe=One-Click"))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		response, err := (&http.Client{Timeout: time.Second * 5}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, response.Body)
		response.Body.Close()
		want := 200
		if method == "PUT" {
			want = 404
		}
		if response.StatusCode != want || response.Header.Get("Set-Cookie") != "" {
			t.Fatal(method, response.StatusCode, response.Header)
		}
	}
}
