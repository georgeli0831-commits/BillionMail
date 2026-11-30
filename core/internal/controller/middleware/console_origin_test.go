package middleware

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

func productionPolicy(t *testing.T) OriginPolicy {
	t.Helper()
	t.Setenv(DeployProfileEnv, ProductionProfile)
	t.Setenv("BILLIONMAIL_OKWHIP_PUBLIC_URL", "https://console.example.com")
	trusted, err := ParseTrustedProxies("172.29.252.14,fd2a:7c19:37::14")
	if err != nil {
		t.Fatal(err)
	}
	policy, err := NewOriginPolicy(trusted)
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

func TestOriginPolicyProduction(t *testing.T) {
	p := productionPolicy(t)
	connector, connector6 := "172.29.252.14:40000", "[fd2a:7c19:37::14]:40000"
	allowed := []struct{ host, origin, remote string }{
		{"console.example.com", "", connector},
		{"console.example.com", "https://console.example.com", connector},
		{"console.example.com:443", "https://console.example.com", connector6},
		{"127.0.0.1:80", "", "127.0.0.1:50000"},
	}
	for _, c := range allowed {
		if !p.Allowed(c.host, c.origin, c.remote) {
			t.Fatalf("expected allowed: %+v", c)
		}
	}
	refused := []struct{ host, origin, remote string }{
		{"console.example.com", "http://console.example.com", connector},
		{"console.example.com", "https://evil.example.org", connector},
		{"console.example.com", "https://console.example.com:8443", connector},
		{"console.example.com", "null", connector},
		{"other.example.com", "", connector},
		{"console.example.com.evil.org", "", connector},
		{"127.0.0.1:4361", "http://127.0.0.1:4361", connector},
		{"console.example.com", "", "172.29.252.13:40000"},
		{"console.example.com", "", "198.51.100.7:40000"},
		{"console.example.com", "", "127.0.0.1:50000"},
		{"127.0.0.1:80", "http://127.0.0.1:80", "127.0.0.1:50000"},
		{"127.0.0.1:80", "", connector},
		{"console.example.com", "", "garbage"},
	}
	for _, c := range refused {
		if p.Allowed(c.host, c.origin, c.remote) {
			t.Fatalf("expected refused: %+v", c)
		}
	}
}

func TestOriginPolicyLocalUnchanged(t *testing.T) {
	t.Setenv(DeployProfileEnv, "")
	t.Setenv("BILLIONMAIL_LOCAL_UI_PORT", "4361")
	p, err := NewOriginPolicy(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Allowed("127.0.0.1:4361", "http://127.0.0.1:4361", "172.29.253.13:1") {
		t.Fatal("local loopback UI must keep working")
	}
	// Without the explicit production profile the public host stays refused,
	// even from a configured connector address.
	trusted, _ := ParseTrustedProxies("172.29.252.14")
	p, _ = NewOriginPolicy(trusted)
	if p.Allowed("console.example.com", "https://console.example.com", "172.29.252.14:1") {
		t.Fatal("public host must need the explicit production profile")
	}
}

func TestOriginPolicyRefusesPartialProduction(t *testing.T) {
	trusted, _ := ParseTrustedProxies("172.29.252.14")
	for _, c := range []struct {
		profile, url string
		trusted      bool
	}{
		{"production", "https://console.example.com", true},
		{ProductionProfile, "https://console.example.com", false},
		{ProductionProfile, "http://console.example.com", true},
		{ProductionProfile, "https://console.example.com:8443", true},
		{ProductionProfile, "https://console.example.com/x", true},
		{ProductionProfile, "https://Console.example.com", true},
		{ProductionProfile, "https://203.0.113.5", true},
		{ProductionProfile, "", true},
	} {
		t.Setenv(DeployProfileEnv, c.profile)
		t.Setenv("BILLIONMAIL_OKWHIP_PUBLIC_URL", c.url)
		set := trusted
		if !c.trusted {
			set = nil
		}
		if _, err := NewOriginPolicy(set); err == nil {
			t.Fatalf("expected startup refusal: %+v", c)
		}
	}
}

// nonLoopbackIPv4 returns an address of this machine that a client can use as
// its source, so the server sees a non-loopback peer like the connector.
func nonLoopbackIPv4(t *testing.T) string {
	t.Helper()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Skip("no interface addresses")
	}
	for _, a := range addrs {
		if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil && !ipnet.IP.IsLoopback() {
			return ipnet.IP.String()
		}
	}
	t.Skip("no non-loopback IPv4 address for a connector-like peer")
	return ""
}

// The real GoFrame request chain as registered in cmd.go: trusted-proxy
// middleware, the global before-serve origin hook, then a handler.
func TestProductionRequestChain(t *testing.T) {
	connector := nonLoopbackIPv4(t)
	t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "true")
	t.Setenv(DeployProfileEnv, ProductionProfile)
	t.Setenv("BILLIONMAIL_OKWHIP_PUBLIC_URL", "https://console.example.com")
	trusted, err := ParseTrustedProxies(connector)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := NewOriginPolicy(trusted)
	if err != nil {
		t.Fatal(err)
	}
	server := g.Server(fmt.Sprintf("production-chain-%d", time.Now().UnixNano()))
	server.SetAddr("0.0.0.0:0")
	server.SetDumpRouterMap(false)
	server.SetLogStdout(false)
	server.Use(TrustedProxy(trusted))
	server.BindHookHandler("/*", ghttp.HookBeforeServe, policy.Hook)
	for _, path := range []string{"/login", "/api/login", "/api/okwhip/auth/google/start", "/api/okwhip/auth/cf/login"} {
		server.BindHandler(path, func(r *ghttp.Request) { r.Response.Write("ok " + r.GetClientIp()) })
	}
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	defer server.Shutdown()
	port := server.GetListenedPort()
	send := func(source, method, path, host, origin string) (int, string) {
		dialer := &net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(source)}, Timeout: 3 * time.Second}
		client := &http.Client{Transport: &http.Transport{DialContext: dialer.DialContext, Proxy: nil}}
		target := source
		request, _ := http.NewRequest(method, fmt.Sprintf("http://%s:%d%s", target, port, path), strings.NewReader("{}"))
		request.Host = host
		if origin != "" {
			request.Header.Set("Origin", origin)
		}
		request.Header.Set("X-Forwarded-For", "198.51.100.77")
		request.Header.Set("Cf-Connecting-Ip", "203.0.113.9")
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, _ := io.ReadAll(response.Body)
		return response.StatusCode, string(body)
	}
	host, origin := "console.example.com", "https://console.example.com"
	// Positive: page, password JSON, Google start and Access entry via the connector.
	for _, c := range []struct{ method, path, origin string }{
		{http.MethodGet, "/login", ""},
		{http.MethodPost, "/api/login", origin},
		{http.MethodPost, "/api/okwhip/auth/google/start", origin},
		{http.MethodGet, "/api/okwhip/auth/cf/login", ""},
	} {
		status, body := send(connector, c.method, c.path, host, c.origin)
		if status != http.StatusOK || body != "ok 203.0.113.9" {
			t.Fatalf("%s %s via connector: %d %q", c.method, c.path, status, body)
		}
	}
	// Negative: wrong Host, wrong Origin, plain-http Origin, non-connector peer.
	for _, c := range []struct{ source, host, origin string }{
		{connector, "evil.example.org", ""},
		{connector, host, "https://evil.example.org"},
		{connector, host, "http://console.example.com"},
		{connector, "127.0.0.1:4361", "http://127.0.0.1:4361"},
		{"127.0.0.1", host, origin},
		{"127.0.0.1", host, ""},
	} {
		if status, _ := send(c.source, http.MethodPost, "/api/login", c.host, c.origin); status != http.StatusForbidden {
			t.Fatalf("expected 403 for %+v, got %d", c, status)
		}
	}
	// The in-namespace health check stays available.
	if status, _ := send("127.0.0.1", http.MethodGet, "/login", "127.0.0.1", ""); status != http.StatusOK {
		t.Fatalf("health check refused: %d", status)
	}
}
