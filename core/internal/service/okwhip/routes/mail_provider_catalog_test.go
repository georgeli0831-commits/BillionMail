package routes

import (
	"billionmail-core/internal/service/okwhip/authz"
	"testing"
)

// Okwhip modification, 2026-12-01: HTTPS email provider settings are
// JWT-protected and never public or readonly.
func TestMailProviderRoutesAreProtected(t *testing.T) {
	catalog, err := authz.FromControllers(Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []authz.Endpoint{{Method: "GET", Path: "/api/okwhip/mail/provider/settings"}, {Method: "POST", Path: "/api/okwhip/mail/provider/settings/save"}} {
		if !catalog.Contains(e.Method, e.Path) || authz.Exempt(e.Method, e.Path) || authz.LegacyExempt(e.Path) || authz.IsReadonly(e.Method, e.Path) {
			t.Fatalf("provider route missing or became public/readonly: %+v", e)
		}
	}
}
