package mailprovider

// Synthetic fixtures only: generated keys and a local server standing in for
// the provider. Nothing reaches Resend.

import (
	"billionmail-core/internal/service/outboundpolicy"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

const key = "re_SyntheticOnlyKey0123456789abcdef"

func isolate(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "supplier")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := settingsPath
	path := filepath.Join(dir, ".okwhip-mail-provider.json")
	settingsPath = func() string { return path }
	t.Cleanup(func() { settingsPath = old })
	t.Setenv("BILLIONMAIL_AI_MASTER_KEY_FILE", filepath.Join(dir, ".ai-master-key"))
	return path
}

func TestSettingsAreWriteOnlyAndEnableNeedsKeyAndDomain(t *testing.T) {
	path := isolate(t)
	if Active() {
		t.Fatal("unconfigured provider must not be active")
	}
	if _, err := SaveSettings(SettingsInput{Enabled: true, Domains: []string{"example.com"}}); err == nil {
		t.Fatal("enabled without a key")
	}
	if _, err := SaveSettings(SettingsInput{Enabled: true, APIKey: key}); err == nil {
		t.Fatal("enabled without a sender domain")
	}
	if _, err := SaveSettings(SettingsInput{APIKey: "sk-not-resend-0123456789"}); err == nil {
		t.Fatal("accepted a non-Resend key")
	}
	if _, err := SaveSettings(SettingsInput{Domains: []string{"bad domain"}}); err == nil {
		t.Fatal("accepted an invalid domain")
	}
	view, err := SaveSettings(SettingsInput{Enabled: true, APIKey: key, Domains: []string{" Example.COM. ", "example.com", "mail.example.org"}})
	if err != nil {
		t.Fatal(err)
	}
	if !view.Enabled || !view.HasKey || !view.Ready || strings.Join(view.Domains, ",") != "example.com,mail.example.org" {
		t.Fatalf("view %+v", view)
	}
	raw, _ := os.ReadFile(path)
	info, _ := os.Stat(path)
	if strings.Contains(string(raw), key) || info.Mode().Perm() != 0o600 {
		t.Fatal("key stored in clear or file mode widened")
	}
	encoded, _ := json.Marshal(view)
	if strings.Contains(string(encoded), key) {
		t.Fatal("view leaked the key")
	}
	// An empty key keeps the stored one; clearing it while enabled is refused.
	if _, err := SaveSettings(SettingsInput{Enabled: true, Domains: []string{"example.com"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveSettings(SettingsInput{Enabled: true, ClearAPIKey: true, Domains: []string{"example.com"}}); err == nil {
		t.Fatal("cleared the key while staying enabled")
	}
	if !Active() {
		t.Fatal("enabled provider must be active")
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if !Active() {
		t.Fatal("unreadable settings must fail closed (no SMTP fallback)")
	}
}

func TestSenderDomainLimitsAndInvalidDomainsNeverReplaceSettings(t *testing.T) {
	path := isolate(t)
	domains := make([]string, 10)
	for i := range domains {
		domains[i] = fmt.Sprintf("sender%d.example.invalid", i)
	}
	view, err := SaveSettings(SettingsInput{Domains: domains})
	if err != nil || len(view.Domains) != 10 || view.Enabled || view.HasKey {
		t.Fatal("ten normalized sender domains must remain valid while disabled", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range [][]string{
		append(append([]string(nil), domains...), "eleventh.example.invalid"),
		{"bad domain"}, {"https://example.invalid"}, {"a@example.invalid"}, {"*.example.invalid"}, {"example.invalid:443"},
	} {
		if _, err := SaveSettings(SettingsInput{Domains: input}); err == nil {
			t.Fatal("invalid sender domains were accepted")
		}
		after, err := os.ReadFile(path)
		if err != nil || string(after) != string(before) {
			t.Fatal("invalid domain save replaced prior private settings")
		}
	}
}

type provider struct {
	server *httptest.Server
	calls  atomic.Int32
	last   *http.Request
	body   map[string]any
	status int
	reply  string
}

func fake(t *testing.T) *provider {
	t.Helper()
	p := &provider{status: 200, reply: `{"id":"synthetic-email-id"}`}
	p.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.calls.Add(1)
		p.last = r.Clone(context.Background())
		raw, _ := io.ReadAll(r.Body)
		p.body = map[string]any{}
		_ = json.Unmarshal(raw, &p.body)
		w.WriteHeader(p.status)
		_, _ = w.Write([]byte(p.reply))
	}))
	t.Cleanup(p.server.Close)
	oldEndpoint, oldClient := endpoint, newHTTPClient
	endpoint = p.server.URL + "/emails"
	newHTTPClient = func() (*http.Client, error) { return p.server.Client(), nil }
	t.Cleanup(func() { endpoint, newHTTPClient = oldEndpoint, oldClient })
	return p
}

func good() Mail {
	return Mail{From: "Sales <sales@example.com>", To: []string{"buyer@example.org"}, Subject: "Pallet quote", HTML: "<p>Hi</p>",
		Headers: map[string]string{"List-Unsubscribe": "<https://example.com/u/1>", "List-Unsubscribe-Post": "List-Unsubscribe=One-Click"}, IdempotencyKey: "bm-0123456789abcdef"}
}

func configure(t *testing.T) {
	isolate(t)
	if _, err := SaveSettings(SettingsInput{Enabled: true, APIKey: key, Domains: []string{"example.com"}}); err != nil {
		t.Fatal(err)
	}
}

func TestDeliverIsGatedBeforeAnyRequest(t *testing.T) {
	configure(t)
	p := fake(t)
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	if _, err := Deliver(context.Background(), good()); !outboundpolicy.IsDisabled(err) {
		t.Fatalf("delivery gate: %v", err)
	}
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "true")
	if _, err := SaveSettings(SettingsInput{Enabled: false, Domains: []string{"example.com"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Deliver(context.Background(), good()); !outboundpolicy.IsDisabled(err) {
		t.Fatalf("switched off provider must keep work pending: %v", err)
	}
	configure(t)
	newHTTPClient = func() (*http.Client, error) { return nil, ErrDisabled }
	if _, err := Deliver(context.Background(), good()); !outboundpolicy.IsDisabled(err) {
		t.Fatalf("no broker must keep work pending: %v", err)
	}
	p = fake(t)
	other := good()
	other.From = "spoof@other.example"
	if _, err := Deliver(context.Background(), other); !errors.Is(err, ErrSender) {
		t.Fatalf("sender domain: %v", err)
	}
	for _, bad := range []func(*Mail){
		func(m *Mail) { m.To = nil },
		func(m *Mail) { m.To = []string{"Name <x@example.org>"} },
		func(m *Mail) { m.Subject = "a\r\nBcc: x@example.org" },
		func(m *Mail) { m.HTML = "" },
		func(m *Mail) { m.Headers = map[string]string{"Bcc": "x@example.org"} },
		func(m *Mail) { m.IdempotencyKey = "" },
	} {
		m := good()
		bad(&m)
		if _, err := Deliver(context.Background(), m); err == nil {
			t.Fatalf("accepted invalid mail %+v", m)
		}
	}
	if p.calls.Load() != 0 {
		t.Fatalf("refused mail reached the provider %d times", p.calls.Load())
	}
}

func TestDeliverSendsOnceAndClassifiesOutcomes(t *testing.T) {
	configure(t)
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "true")
	p := fake(t)
	result, err := Deliver(context.Background(), good())
	if err != nil || result.ID != "synthetic-email-id" {
		t.Fatalf("result %+v %v", result, err)
	}
	if p.last.Method != "POST" || p.last.URL.Path != "/emails" || p.last.Header.Get("Authorization") != "Bearer "+key ||
		p.last.Header.Get("Idempotency-Key") != "bm-0123456789abcdef" || p.last.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("request %s %s %v", p.last.Method, p.last.URL, p.last.Header)
	}
	want := []string{"from", "headers", "html", "subject", "to"}
	got := []string{}
	for k := range p.body {
		got = append(got, k)
	}
	if len(got) != len(want) {
		t.Fatalf("fields %v", p.body)
	}
	if p.body["from"] != `"Sales" <sales@example.com>` {
		t.Fatalf("from %v", p.body["from"])
	}
	for status, want := range map[int]error{422: ErrRejected, 403: ErrRejected, 500: ErrUncertain, 409: ErrUncertain, 408: ErrUncertain} {
		p.status = status
		before := p.calls.Load()
		if _, err := Deliver(context.Background(), good()); !errors.Is(err, want) || outboundpolicy.IsDisabled(err) {
			t.Fatalf("HTTP %d: %v", status, err)
		}
		if p.calls.Load()-before != 1 {
			t.Fatalf("HTTP %d retried", status)
		}
	}
	p.status, p.reply = 200, `{}`
	if _, err := Deliver(context.Background(), good()); !errors.Is(err, ErrUncertain) {
		t.Fatalf("2xx without id must be uncertain: %v", err)
	}
	p.server.Close()
	if _, err := Deliver(context.Background(), good()); !errors.Is(err, ErrUncertain) {
		t.Fatalf("transport failure must be uncertain: %v", err)
	}
}

// Production shape: legacy SMTP flag false; only the HTTPS ceiling opens the
// provider, and the owner switch still decides.
func TestHTTPSCeilingOpensOnlyTheProviderWithOwnerSwitch(t *testing.T) {
	configure(t)
	p := fake(t)
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	t.Setenv(outboundpolicy.EnvHTTPSPermitted, "false")
	if _, err := Deliver(context.Background(), good()); !outboundpolicy.IsDisabled(err) || p.calls.Load() != 0 {
		t.Fatalf("no ceiling must stop before any request: %v", err)
	}
	t.Setenv(outboundpolicy.EnvHTTPSPermitted, "true")
	if !outboundpolicy.HTTPSRouteActive() || outboundpolicy.Enabled() {
		t.Fatal("registered owner switch must drive the route without opening SMTP")
	}
	if r, err := Deliver(context.Background(), good()); err != nil || r.ID != "synthetic-email-id" || p.calls.Load() != 1 {
		t.Fatalf("ceiling plus owner switch: %v %+v", err, r)
	}
	if _, err := SaveSettings(SettingsInput{Enabled: false, Domains: []string{"example.com"}}); err != nil {
		t.Fatal(err)
	}
	if outboundpolicy.HTTPSRouteActive() || outboundpolicy.MessagesEnabled() {
		t.Fatal("owner switch off must close the message gate")
	}
	if _, err := Deliver(context.Background(), good()); !outboundpolicy.IsDisabled(err) || p.calls.Load() != 1 {
		t.Fatalf("owner switch off must keep work pending: %v", err)
	}
	view, err := GetSettings()
	if err != nil || !view.HTTPSPermitted || view.DeliveryEnabled {
		t.Fatalf("view must show the ceiling separately from SMTP: %+v %v", view, err)
	}
}

func TestOwnerSwitchIsRecheckedRightBeforeTheRequest(t *testing.T) {
	configure(t)
	p := fake(t)
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	t.Setenv(outboundpolicy.EnvHTTPSPermitted, "true")
	real := newHTTPClient
	newHTTPClient = func() (*http.Client, error) {
		if _, err := SaveSettings(SettingsInput{Enabled: false, Domains: []string{"example.com"}}); err != nil {
			t.Fatal(err)
		}
		return real()
	}
	if r, err := Deliver(context.Background(), good()); !outboundpolicy.IsDisabled(err) || r.ID != "" || p.calls.Load() != 0 {
		t.Fatalf("owner switched off after loadConfig must not POST: %v %+v calls=%d", err, r, p.calls.Load())
	}
}
