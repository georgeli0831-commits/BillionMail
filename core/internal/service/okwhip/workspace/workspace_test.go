package workspace

import "testing"

func TestCookieDomainIsTheConsoleParent(t *testing.T) {
	for url, want := range map[string]struct {
		domain string
		secure bool
	}{
		"https://console.okwhipwholesale.com": {"okwhipwholesale.com", true},
		"https://console.example.test":        {"example.test", true},
		"https://example.test":                {"", true},
		"http://127.0.0.1:4361":               {"", false},
		"":                                    {"", false},
	} {
		t.Setenv("BILLIONMAIL_OKWHIP_PUBLIC_URL", url)
		domain, secure := cookieDomain()
		if domain != want.domain || secure != want.secure {
			t.Fatalf("%q: got %q %v", url, domain, secure)
		}
	}
	for i := 0; i < 50; i++ {
		if id := newID(0); !sidPattern.MatchString(id) {
			t.Fatalf("weak id %q", id)
		}
	}
}
