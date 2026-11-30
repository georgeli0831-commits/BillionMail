package middleware

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

func TestParseTrustedProxiesRefusesWideningInput(t *testing.T) {
	for _, raw := range []string{"172.29.252.0/24", "connector", "0.0.0.0", "::", "fe80::1%eth0", "172.29.252.14,172.29.252.14", "ff02::1"} {
		if _, err := ParseTrustedProxies(raw); err == nil {
			t.Fatalf("expected refusal for %q", raw)
		}
	}
	trusted, err := ParseTrustedProxies(" 172.29.252.14 , fd2a:7c19:37::14 ")
	if err != nil || len(trusted) != 2 {
		t.Fatalf("expected two exact addresses, got %v %v", trusted, err)
	}
	if empty, err := ParseTrustedProxies(""); err != nil || len(empty) != 0 {
		t.Fatal("unset configuration must stay a no-op")
	}
}

func TestNormalizeClientIP(t *testing.T) {
	trusted, err := ParseTrustedProxies("172.29.252.14,fd2a:7c19:37::14")
	if err != nil {
		t.Fatal(err)
	}
	spoof := func() http.Header {
		h := http.Header{}
		h.Set("X-Forwarded-For", "127.0.0.1, 10.0.0.1")
		h.Set("X-Real-IP", "127.0.0.1")
		h.Set("Proxy-Client-IP", "127.0.0.1")
		h.Set("WL-Proxy-Client-IP", "127.0.0.1")
		h["HTTP_CLIENT_IP"] = []string{"127.0.0.1"}
		h["HTTP_X_FORWARDED_FOR"] = []string{"127.0.0.1"}
		h["x-forwarded-for"] = []string{"127.0.0.1"}
		return h
	}
	cases := []struct {
		name, remote, vouched, want string
	}{
		{"connector v4 vouches", "172.29.252.14:51000", "203.0.113.9", "203.0.113.9"},
		{"connector v6 vouches", "[fd2a:7c19:37::14]:51000", "2001:db8::9", "2001:db8::9"},
		{"mapped connector", "[::ffff:172.29.252.14]:51000", "::ffff:203.0.113.9", "203.0.113.9"},
		{"connector without header", "172.29.252.14:51000", "", ""},
		{"connector with garbage", "172.29.252.14:51000", "127.0.0.1, 1.2.3.4", ""},
		{"untrusted peer", "172.29.252.99:51000", "203.0.113.9", ""},
		{"loopback peer", "127.0.0.1:51000", "203.0.113.9", ""},
	}
	for _, c := range cases {
		h := spoof()
		if c.vouched != "" {
			h.Set("Cf-Connecting-Ip", c.vouched)
		}
		NormalizeClientIP(h, c.remote, trusted)
		for _, name := range spoofableClientIPHeaders {
			spellings := 0
			for key := range h {
				if strings.EqualFold(key, name) {
					spellings++
				}
			}
			allowed := 0
			if c.want != "" && (name == "X-Forwarded-For" || name == "X-Real-IP") {
				allowed = 1
			}
			if spellings != allowed {
				t.Fatalf("%s: %d spellings of %s survived", c.name, spellings, name)
			}
		}
		if got := h.Get("X-Forwarded-For"); got != c.want {
			t.Fatalf("%s: X-Forwarded-For = %q, want %q", c.name, got, c.want)
		}
		if got := h.Get("X-Real-IP"); got != c.want {
			t.Fatalf("%s: X-Real-IP = %q, want %q", c.name, got, c.want)
		}
		if c.name == "untrusted peer" && h.Get("Cf-Connecting-Ip") != "" {
			t.Fatal("untrusted peer must not keep a vouched address")
		}
	}
}

func TestNormalizeClientIPRefusesRepeatedVouch(t *testing.T) {
	trusted, _ := ParseTrustedProxies("172.29.252.14")
	h := http.Header{}
	h["Cf-Connecting-Ip"] = []string{"203.0.113.9"}
	h["cf-connecting-ip"] = []string{"198.51.100.1"}
	NormalizeClientIP(h, "172.29.252.14:1", trusted)
	if h.Get("X-Forwarded-For") != "" {
		t.Fatal("ambiguous vouched address must be ignored")
	}
}

// The real framework path: the login throttle and IP whitelist read
// GetClientIp after this middleware.
func TestTrustedProxyFrameworkClientIP(t *testing.T) {
	for _, c := range []struct {
		name, trusted, want string
	}{
		{"connector vouches", "127.0.0.1", "203.0.113.9"},
		{"peer not trusted", "172.29.252.14", "127.0.0.1"},
	} {
		trusted, err := ParseTrustedProxies(c.trusted)
		if err != nil {
			t.Fatal(err)
		}
		server := g.Server(fmt.Sprintf("trusted-proxy-%d", time.Now().UnixNano()))
		server.SetAddr("127.0.0.1:0")
		server.SetDumpRouterMap(false)
		server.SetLogStdout(false)
		server.Use(TrustedProxy(trusted))
		server.BindHandler("/ip", func(r *ghttp.Request) { r.Response.Write(r.GetClientIp()) })
		if err := server.Start(); err != nil {
			t.Fatal(err)
		}
		request, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/ip", server.GetListenedPort()), nil)
		request.Header.Set("X-Forwarded-For", "198.51.100.77")
		request.Header.Set("X-Real-IP", "198.51.100.77")
		request.Header.Set("Cf-Connecting-Ip", "203.0.113.9")
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		_ = server.Shutdown()
		if string(body) != c.want {
			t.Fatalf("%s: client IP %q, want %q", c.name, body, c.want)
		}
	}
}
