package routes

import (
	"billionmail-core/internal/service/okwhip/authz"
	"testing"
)

// Okwhip modification, 2026-11-30: six unauthenticated sign-in
// entry points (each verifies its own credential) and JWT-protected routes,
// including the owner's optional sign-in settings (2026-12-01).
func TestUnifiedSignInRoutesAreExactAndClassified(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	catalog, err := authz.FromControllers(Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	public := []authz.Endpoint{{Method: "GET", Path: "/api/okwhip/auth/methods"}, {Method: "POST", Path: "/api/okwhip/auth/google/start"},
		{Method: "GET", Path: "/api/okwhip/auth/google/callback"}, {Method: "POST", Path: "/api/okwhip/auth/exchange"},
		{Method: "GET", Path: "/api/okwhip/auth/cf/login"}, {Method: "GET", Path: "/api/okwhip/auth/cf/bind"}}
	protected := []authz.Endpoint{{Method: "POST", Path: "/api/okwhip/auth/google/bind"}, {Method: "POST", Path: "/api/okwhip/auth/access/prepare"},
		{Method: "GET", Path: "/api/okwhip/auth/identities"}, {Method: "POST", Path: "/api/okwhip/auth/unbind"},
		{Method: "POST", Path: "/api/okwhip/auth/bind/commit"}, {Method: "POST", Path: "/api/okwhip/auth/email"},
		{Method: "GET", Path: "/api/okwhip/auth/settings"}, {Method: "POST", Path: "/api/okwhip/auth/settings/save"}}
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
