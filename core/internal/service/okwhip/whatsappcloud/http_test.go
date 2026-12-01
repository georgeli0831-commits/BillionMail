package whatsappcloud

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

// The real GoFrame exact routes: plain-text challenge, status codes, and no
// content echoed back. Synthetic only.
func TestWebhookHTTPRoutes(t *testing.T) {
	f := newFixture(t)
	if err := gdb.SetConfig(gdb.Config{"default": {f.node}}); err != nil {
		t.Fatal(err)
	}
	s := g.Server(fmt.Sprintf("wa-cloud-%d", time.Now().UnixNano()))
	s.SetAddr("127.0.0.1:0")
	s.SetDumpRouterMap(false)
	s.SetLogStdout(false)
	Register(s)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	base := fmt.Sprintf("http://127.0.0.1:%d%s", s.GetListenedPort(), WebhookPath)
	do := func(method, url, sig string, body []byte) (int, string, http.Header) {
		req, _ := http.NewRequest(method, url, bytes.NewReader(body))
		if sig != "" {
			req.Header.Set("X-Hub-Signature-256", sig)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw), resp.Header
	}
	raw := delivery(wabaID, phoneID, []msg{{"wamid.SyntheticHTTP00001", customer, time.Now().Unix()}}, nil)
	if code, _, _ := do("GET", base+"?hub.mode=subscribe&hub.verify_token=x&hub.challenge=1", "", nil); code != 404 {
		t.Fatalf("unconfigured verification: %d", code)
	}
	if code, _, _ := do("POST", base, sign(raw), raw); code != 404 {
		t.Fatalf("unconfigured delivery: %d", code)
	}
	view, err := SaveSettings(fullSettings())
	if err != nil {
		t.Fatal(err)
	}
	code, body, header := do("GET", base+"?hub.mode=subscribe&hub.verify_token="+view.VerifyToken+"&hub.challenge=1158201444", "", nil)
	if code != 200 || body != "1158201444" || !strings.HasPrefix(header.Get("Content-Type"), "text/plain") || header.Get("Cache-Control") != "no-store" {
		t.Fatalf("verification: %d %q %v", code, body, header)
	}
	if code, _, _ := do("GET", base+"?hub.mode=subscribe&hub.verify_token=wrong&hub.challenge=1", "", nil); code != 401 {
		t.Fatalf("wrong verify token: %d", code)
	}
	if code, body, _ := do("POST", base, "sha256="+strings.Repeat("0", 64), raw); code != 401 || strings.Contains(body, "Synthetic") {
		t.Fatalf("bad signature: %d %s", code, body)
	}
	code, body, _ = do("POST", base, sign(raw), raw)
	if code != 200 || strings.Contains(body, "Synthetic inbound") || !strings.Contains(body, `"messages":1`) {
		t.Fatalf("signed delivery: %d %s", code, body)
	}
	big := make([]byte, MaxBody+10)
	if code, _, _ := do("POST", base, sign(big), big); code != 413 {
		t.Fatalf("oversized delivery: %d", code)
	}
	if n := f.count(`SELECT COUNT(*) FROM okwhip_whatsapp_cloud_inbound`); n != 1 {
		t.Fatalf("stored rows: %d", n)
	}
}
