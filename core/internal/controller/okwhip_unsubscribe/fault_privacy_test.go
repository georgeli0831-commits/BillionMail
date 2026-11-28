package okwhip_unsubscribe_test

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/glog"
)

// Unlike the successful-page privacy test, these POSTs execute real storage
// failures. Typed faults emit an operational warning and return 503 without
// raising a framework error; error logging remains enabled and all files are read.
func TestPublicHandled503PrivacyInOperationalAndFrameworkLogs(t *testing.T) {
	f := newFixtureLogging(t, true)
	const email = "fault-private@example.invalid"
	link := f.issue(t, email, 1)
	f.exec(t, `INSERT INTO bm_contacts(email,group_id,active) VALUES (?,1,1)`, email)
	f.exec(t, `DROP TABLE okwhip_unsubscribe_audit`)

	var mu sync.Mutex
	var operational strings.Builder
	previous := g.Log().GetConfig().Handlers
	g.Log().SetHandlers(func(ctx context.Context, in *glog.HandlerInput) {
		mu.Lock()
		defer mu.Unlock()
		operational.WriteString(in.String(false))
	})
	t.Cleanup(func() { g.Log().SetHandlers(previous...) })

	for _, request := range []struct{ path, body string }{
		{"/api/okwhip/unsubscribe?token=" + link.Token, "List-Unsubscribe=One-Click"},
		{"/api/okwhip/unsubscribe", "manual=yes&email=" + url.QueryEscape(email)},
	} {
		req, err := http.NewRequest(http.MethodPost, f.origin+request.path, strings.NewReader(request.body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Referer", "https://synthetic.example.invalid/?token="+link.Token+"&email="+url.QueryEscape(email))
		req.Header.Set("User-Agent", "synthetic-private-ua/"+link.Token+"/"+email)
		response, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, readErr := io.ReadAll(response.Body)
		response.Body.Close()
		if readErr != nil || response.StatusCode != 503 || response.Header.Get("Retry-After") == "" || !strings.Contains(string(body), "retry") {
			t.Fatal(response.StatusCode, string(body), readErr)
		}
	}

	var access, errorOutput, allOutput string
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		access, errorOutput, allOutput = frameworkLogs(t, f.logDir)
		if strings.Count(access, `503 "POST`) >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	warningOutput := operational.String()
	mu.Unlock()
	if strings.Count(warningOutput, "reason=storage") != 2 || !regexp.MustCompile(`unsubscribe unavailable time=\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ reason=storage`).MatchString(warningOutput) {
		t.Fatal("operational timestamp/reason missing", warningOutput)
	}
	if strings.Count(access, `503 "POST`) != 2 || strings.Count(access, "/api/okwhip/unsubscribe") != 2 || strings.Count(access, "public-unsubscribe") != 2 || !strings.Contains(access, "127.0.0.1") {
		t.Fatal("real 503 access metadata missing", access)
	}
	for _, output := range []string{warningOutput, access, errorOutput, allOutput} {
		for _, private := range []string{email, url.QueryEscape(email), link.Token, "synthetic-private-ua", "synthetic.example.invalid/?token="} {
			if strings.Contains(output, private) {
				t.Fatal("handled 503 emitted private log value", private)
			}
		}
	}
	if errorOutput == "" {
		t.Log("Handled missing-audit 503s emitted two operational warnings and two real access lines; no framework error log was emitted because the handler returned a typed response.")
	}
	if f.count(t, `SELECT COUNT(*) FROM bm_contacts WHERE active=1`) != 1 || f.count(t, `SELECT COUNT(*) FROM okwhip_suppressions`) != 0 {
		t.Fatal("failed private requests partially mutated opt-out state")
	}
}

func frameworkLogs(t *testing.T, dir string) (access, errorOutput, all string) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		all += text
		if strings.Contains(filepath.Base(file), "access") {
			access += text
		}
		if strings.Contains(filepath.Base(file), "error") {
			errorOutput += text
		}
	}
	return
}
