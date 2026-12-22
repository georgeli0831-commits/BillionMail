package abtracking

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAmandaDestinationPolicy(t *testing.T) {
	const host = "https://okwhipwholesale.com"
	const wa = "https://wa.me/15555550123?text="
	for _, u := range []string{
		host, host + "/", WholesaleURL, host + "/wholesale/#quote", host + "/products/cream-chargers",
		"https://www.okwhipwholesale.com/products", "https://wa.me/15555550123", wa + "Send%20a%20quote%21",
	} {
		if !AllowedAmandaTarget(u) {
			t.Errorf("rejected approved target %q", u)
		}
	}
	for _, u := range []string{
		"", "http://okwhipwholesale.com", "//okwhipwholesale.com", host + ":443",
		host + "@example.invalid", host + ".example.invalid", host + "/unsubscribe", host + "/products/unsubscribe",
		host + "/api/unsubscribe", host + "/admin", host + "/wholesale?next=https://example.invalid",
		host + "/products/..", host + "/products/%2e%2e", host + "//example.invalid", host + "/products\\@example.invalid",
		host + "\r\nLocation: /", host + "/#unsubscribe", "mailto:a@example.invalid", "https://wa.me/", "https://wa.me/redirect",
		wa + "hello%0A", wa + "bad%FF", wa + "bad%", wa + "hello&redirect=x", wa + strings.Repeat("a", 1024),
	} {
		if AllowedAmandaTarget(u) {
			t.Errorf("accepted unsafe target %q", u)
		}
	}
}

func TestAmandaIgnoreAutomatedRequests(t *testing.T) {
	for _, ua := range []string{
		"", "Mozilla/5.0", "curl/8", "Mozilla/5.0 (compatible; Googlebot/2.1)",
		"Microsoft SafeLinks", "Proofpoint URL Defense", "Mimecast", "HeadlessChrome", "facebookexternalhit/1.1",
	} {
		req := httptest.NewRequest("GET", PublicPath, nil)
		req.Header.Set("User-Agent", ua)
		if !automaticRequest(req) {
			t.Errorf("counted %q", ua)
		}
	}
	req := httptest.NewRequest("GET", PublicPath, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone) AppleWebKit/605.1.15 Mobile")
	if automaticRequest(req) {
		t.Fatal("missed interactive request")
	}
	for _, name := range []string{"Sec-Purpose", "Purpose", "X-Purpose", "X-Moz"} {
		req.Header.Set(name, "PreFetch;anonymous-client-ip")
		if !automaticRequest(req) {
			t.Errorf("counted %s", name)
		}
		req.Header.Del(name)
	}
	req.Method = http.MethodHead
	if !automaticRequest(req) {
		t.Fatal("counted HEAD")
	}
}

func TestAmandaStrictRequest(t *testing.T) {
	token, err := newToken()
	if err != nil || rawToken("m="+token, "m=") != token || requestToken("m="+token) != "" {
		t.Fatal("token domains not isolated")
	}
	for _, p := range []string{
		"?m=", "?m=" + token + "=", "?m=" + token + "&next=https://example.invalid",
		"?m=" + token + "&m=" + token, "?token=" + token, "?m=" + strings.Repeat("!", 43), "/?m=" + token,
	} {
		req := httptest.NewRequest("GET", PublicPath+p, nil)
		w := httptest.NewRecorder()
		AmandaHandler(nil).ServeHTTP(w, req)
		if w.Code != 404 || w.Header().Get("Location") != "" || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Fatal("invalid request reached database or exposed response")
		}
	}
}
