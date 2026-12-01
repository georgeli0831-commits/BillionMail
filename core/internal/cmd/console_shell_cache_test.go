package cmd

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

func TestConsoleShellDoesNotReuseCachedHTML(t *testing.T) {
	directory := t.TempDir()
	if err := os.Mkdir(filepath.Join(directory, "static"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"index.html":             "<!doctype html><html>current-shell</html>",
		"static/app.1234abcd.js": "current-asset",
		"unsubscribe.html":       "unsubscribe-confirmation",
	} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	server := g.Server(fmt.Sprintf("console-shell-cache-%d", time.Now().UnixNano()))
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	server.SetLogStdout(false)
	server.SetServerRoot(directory)
	server.SetFileServerEnabled(true)
	server.BindHookHandler("/*", ghttp.HookBeforeServe, func(r *ghttp.Request) {
		if strings.HasPrefix(r.URL.Path, "/static/") {
			r.Response.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		if r.URL.Path == "/unsubscribe.html" {
			r.Response.Header().Set("Cache-Control", "no-store")
			r.Response.Header().Set("Referrer-Policy", "no-referrer")
		}
		prepareConsoleShell(r, false)
	})
	server.BindHandler("/api/example", func(r *ghttp.Request) {
		r.Response.Header().Set("Cache-Control", "private, max-age=0")
		r.Response.Write("api-response")
	})
	server.BindHandler("/write-response", func(r *ghttp.Request) {
		r.Response.Header().Set("Cache-Control", "private, max-age=0")
		prepareConsoleShell(r, true)
		r.Response.Write("write-response")
	})
	server.BindHandler("/*any", func(r *ghttp.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			r.Response.WriteHeader(http.StatusNotFound)
			return
		}
		prepareConsoleShell(r, true)
		r.Response.ServeFile(filepath.Join(directory, "index.html"))
	})
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown() })
	origin := fmt.Sprintf("http://127.0.0.1:%d", server.GetListenedPort())
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil}}
	request := func(method, path string, conditional bool) (int, http.Header, string) {
		t.Helper()
		req, err := http.NewRequest(method, origin+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if conditional {
			req.Header.Set("If-Modified-Since", time.Now().Add(24*time.Hour).UTC().Format(http.TimeFormat))
			req.Header.Set("If-None-Match", "*")
		}
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, response.Header, string(body)
	}
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		for _, path := range []string{"/", "/index.html", "/login", "/overview", "/template/ai-template/example"} {
			t.Run(method+path, func(t *testing.T) {
				status, headers, body := request(method, path, true)
				if status != http.StatusOK || headers.Get("Cache-Control") != "no-store" {
					t.Fatalf("shell reused cached HTML: status=%d cache=%q", status, headers.Get("Cache-Control"))
				}
				if method == http.MethodGet && !strings.Contains(body, "current-shell") {
					t.Fatalf("current shell body missing: %q", body)
				}
			})
		}
	}
	status, headers, body := request(http.MethodGet, "/static/app.1234abcd.js", false)
	if status != http.StatusOK || body != "current-asset" || headers.Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("asset cache policy changed: status=%d cache=%q body=%q", status, headers.Get("Cache-Control"), body)
	}
	status, headers, _ = request(http.MethodGet, "/static/app.1234abcd.js", true)
	if status != http.StatusNotModified || headers.Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("asset conditional cache disabled: status=%d cache=%q", status, headers.Get("Cache-Control"))
	}
	status, headers, body = request(http.MethodGet, "/api/example", true)
	if status != http.StatusOK || body != "api-response" || headers.Get("Cache-Control") != "private, max-age=0" {
		t.Fatalf("API response changed: status=%d cache=%q body=%q", status, headers.Get("Cache-Control"), body)
	}
	status, headers, body = request(http.MethodPost, "/write-response", false)
	if status != http.StatusOK || body != "write-response" || headers.Get("Cache-Control") != "private, max-age=0" {
		t.Fatalf("non-GET response changed: status=%d cache=%q body=%q", status, headers.Get("Cache-Control"), body)
	}
	status, headers, body = request(http.MethodGet, "/unsubscribe.html", false)
	if status != http.StatusOK || body != "unsubscribe-confirmation" || headers.Get("Cache-Control") != "no-store" || headers.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("unsubscribe privacy changed: status=%d headers=%v", status, headers)
	}
}
