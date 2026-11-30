package routes

import (
	"billionmail-core/internal/service/okwhip/authz"
	"testing"
)

// Okwhip modification, 2026-11-30: six unauthenticated sign-in
// entry points (each verifies its own credential) and six JWT-protected routes.
func TestUnifiedSignInRoutesAreExactAndClassified(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	catalog, err := authz.FromControllers(Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	public := []authz.Endpoint{{"GET", "/api/okwhip/auth/methods"}, {"POST", "/api/okwhip/auth/google/start"},
		{"GET", "/api/okwhip/auth/google/callback"}, {"POST", "/api/okwhip/auth/exchange"},
		{"GET", "/api/okwhip/auth/cf/login"}, {"GET", "/api/okwhip/auth/cf/bind"}}
	protected := []authz.Endpoint{{"POST", "/api/okwhip/auth/google/bind"}, {"POST", "/api/okwhip/auth/access/prepare"},
		{"GET", "/api/okwhip/auth/identities"}, {"POST", "/api/okwhip/auth/unbind"},
		{"POST", "/api/okwhip/auth/bind/commit"}, {"POST", "/api/okwhip/auth/email"}}
	for _, e := range public {
		if !catalog.Contains(e.Method, e.Path) || !authz.Exempt(e.Method, e.Path) {
			t.Fatalf("sign-in entry point missing or not public: %+v", e)
		}
	}
	for _, e := range protected {
		if !catalog.Contains(e.Method, e.Path) || authz.Exempt(e.Method, e.Path) || authz.LegacyExempt(e.Path) || authz.IsReadonly(e.Method, e.Path) {
			t.Fatalf("binding route missing or became public/readonly: %+v", e)
		}
	}
	count := 0
	for _, e := range catalog.Endpoints() {
		if len(e.Path) > len("/api/okwhip/auth/") && e.Path[:len("/api/okwhip/auth/")] == "/api/okwhip/auth/" {
			count++
		}
	}
	if count != len(public)+len(protected) {
		t.Fatalf("unexpected sign-in routes: %d", count)
	}
}
