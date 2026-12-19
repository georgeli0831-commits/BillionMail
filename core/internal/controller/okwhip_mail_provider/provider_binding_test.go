package okwhip_mail_provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	v1 "billionmail-core/api/okwhip_mail_provider/v1"
	"billionmail-core/internal/service/middlewares"
	"billionmail-core/internal/service/okwhip/mailprovider"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

type providerBindingProbe struct {
	controller ControllerV1
	calls      atomic.Int32
	senders    atomic.Pointer[[]mailprovider.SenderIdentity]
	latest     atomic.Pointer[v1.SettingsSaveReq]
}

func (p *providerBindingProbe) SettingsSave(ctx context.Context, req *v1.SettingsSaveReq) (*v1.SettingsRes, error) {
	p.calls.Add(1)
	p.senders.Store(&req.SenderIdentities)
	p.latest.Store(req)
	return p.controller.SettingsSave(ctx, req)
}

// Keep the real GF JSON binding/validation and production controller. No
// account context is installed: a valid request must reach the existing admin
// refusal, never provider storage, password verification or a network client.
func TestProviderHTTPBindsDomainArrayBeforeOwnerGuard(t *testing.T) {
	var saves atomic.Int32
	previousSave := saveProviderSettings
	saveProviderSettings = func(mailprovider.SettingsInput) (mailprovider.SettingsView, error) {
		saves.Add(1)
		return mailprovider.SettingsView{}, errors.New("synthetic save must not run before owner checks")
	}
	t.Cleanup(func() { saveProviderSettings = previousSave })
	probe := &providerBindingProbe{}
	server := g.Server(fmt.Sprintf("provider-binding-%d", time.Now().UnixNano()))
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	server.SetLogStdout(false)
	server.Group("/api", func(group *ghttp.RouterGroup) {
		group.Middleware(middlewares.HandleApiResponse)
		group.Bind(probe)
	})
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown() })
	client := http.Client{Timeout: 3 * time.Second}
	post := func(domains any, password string, senders ...any) (message string, success bool) {
		t.Helper()
		payload := map[string]any{"enabled": false, "api_key": "", "clear_api_key": false, "domains": domains, "password": password}
		if len(senders) > 0 {
			payload["sender_identities"] = senders[0]
		}
		if len(senders) > 2 {
			payload["default_sender_email"] = senders[1]
			payload["postal_address"] = senders[2]
		}
		body, _ := json.Marshal(payload)
		response, err := client.Post(fmt.Sprintf("http://127.0.0.1:%d/api/okwhip/mail/provider/settings/save", server.GetListenedPort()), "application/json", strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		raw, err := io.ReadAll(response.Body)
		var result struct {
			Success bool   `json:"success"`
			Message string `json:"msg"`
		}
		if err != nil || json.Unmarshal(raw, &result) != nil || response.StatusCode != http.StatusOK {
			t.Fatalf("unexpected local fixture response: status=%d read_error=%v", response.StatusCode, err)
		}
		return result.Message, result.Success
	}
	for _, count := range []int{0, 1, 10} {
		domains := make([]string, count)
		if count > 0 {
			domains[0] = "okwhipwholesale.com"
		}
		for i := 1; i < count; i++ {
			domains[i] = fmt.Sprintf("sender%d.example.invalid", i)
		}
		before := probe.calls.Load()
		message, success := post(domains, "synthetic-current-password")
		if success || message != errAdmin.Error() || probe.calls.Load() != before+1 {
			t.Fatalf("valid %d-item domain array did not reach the existing owner guard: message=%q calls=%d", count, message, probe.calls.Load()-before)
		}
	}
	if bound := probe.senders.Load(); bound == nil || *bound != nil {
		t.Fatal("legacy payload with no sender field must preserve identities")
	}
	if bound := probe.latest.Load(); bound == nil || bound.DefaultSenderEmail != nil || bound.PostalAddress != nil {
		t.Fatal("legacy payload with no defaults must preserve saved defaults")
	}
	message, success := post([]string{"example.invalid"}, "synthetic-current-password", []map[string]any{
		{"email": "sales@example.invalid", "display_name": "Synthetic wholesale", "reply_to": "sales@example.invalid", "reply_confirmed": true},
	}, "sales@example.invalid", "100 Synthetic Avenue")
	if bound := probe.senders.Load(); success || message != errAdmin.Error() || bound == nil || len(*bound) != 1 ||
		(*bound)[0] != (mailprovider.SenderIdentity{Email: "sales@example.invalid", DisplayName: "Synthetic wholesale", ReplyTo: "sales@example.invalid", ReplyConfirmed: true}) {
		t.Fatal("sender JSON fields did not bind before the owner guard")
	}
	if bound := probe.latest.Load(); bound == nil || bound.DefaultSenderEmail == nil || *bound.DefaultSenderEmail != "sales@example.invalid" ||
		bound.PostalAddress == nil || *bound.PostalAddress != "100 Synthetic Avenue" {
		t.Fatal("default and postal JSON fields did not bind before the owner guard")
	}
	message, success = post([]string{"example.invalid"}, "synthetic-current-password", []map[string]any{}, "", "")
	if bound := probe.senders.Load(); success || message != errAdmin.Error() || bound == nil || *bound == nil || len(*bound) != 0 {
		t.Fatal("explicit empty sender list must clear identities")
	}
	if bound := probe.latest.Load(); bound == nil || bound.DefaultSenderEmail == nil || *bound.DefaultSenderEmail != "" ||
		bound.PostalAddress == nil || *bound.PostalAddress != "" {
		t.Fatal("explicit blank string defaults must bind distinctly from omission")
	}
	message, success = post([]string{"example.invalid"}, "synthetic-current-password", make([]mailprovider.SenderIdentity, 6))
	if success || message != "HTTPS 发件身份最多 5 个" {
		t.Fatal("oversized sender list was not rejected")
	}
	for _, duplicates := range []bool{false, true} {
		domains := make([]string, 11)
		for i := range domains {
			domains[i] = fmt.Sprintf("sender%d.example.invalid", i)
			if duplicates {
				domains[i] = "example.invalid"
			}
		}
		before := probe.calls.Load()
		message, success := post(domains, "synthetic-current-password")
		if success || message != "发件域名最多 10 个" || probe.calls.Load() != before+1 {
			t.Fatal("submitted array count was not rejected before owner/database/provider work")
		}
	}
	before := probe.calls.Load()
	message, success = post("example.invalid", "synthetic-current-password")
	if success || probe.calls.Load() != before || !strings.Contains(message, "array") {
		t.Fatal("non-array domain input reached the controller")
	}
	before = probe.calls.Load()
	message, success = post([]string{"example.invalid"}, "")
	if success || probe.calls.Load() != before || !strings.Contains(message, "required") {
		t.Fatal("required password validation no longer precedes the controller")
	}
	if saves.Load() != 0 {
		t.Fatal("an oversized, malformed or unauthorized request reached private provider storage")
	}
}
