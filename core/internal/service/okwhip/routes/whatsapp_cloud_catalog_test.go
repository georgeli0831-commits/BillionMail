package routes

import (
	"billionmail-core/internal/service/okwhip/authz"
	"testing"
)

// Okwhip modification, 2026-12-01: the WhatsApp Cloud API admin routes exist
// only with the W1 workspace, are JWT-protected and never public or readonly.
// The Meta webhook is an exact self-verifying route outside the API group.
func TestWhatsAppCloudRoutesAreProtectedAndW1Only(t *testing.T) {
	routes := []authz.Endpoint{{Method: "GET", Path: "/api/okwhip/whatsapp/cloud/settings"}, {Method: "POST", Path: "/api/okwhip/whatsapp/cloud/settings/save"},
		{Method: "GET", Path: "/api/okwhip/whatsapp/cloud/inbox"}, {Method: "GET", Path: "/api/okwhip/whatsapp/cloud/sent"}, {Method: "POST", Path: "/api/okwhip/whatsapp/cloud/send"}}
	for _, flag := range []string{"W1", "U3", "U1", "BM4"} {
		t.Setenv("BILLIONMAIL_OKWHIP_"+flag+"_ENABLED", "true")
	}
	catalog, err := authz.FromControllers(Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range routes {
		if !catalog.Contains(e.Method, e.Path) || authz.Exempt(e.Method, e.Path) || authz.LegacyExempt(e.Path) || authz.IsReadonly(e.Method, e.Path) {
			t.Fatalf("cloud route missing or became public/readonly: %+v", e)
		}
	}
	for _, method := range []string{"GET", "POST"} {
		if catalog.Contains(method, "/api/okwhip/whatsapp/webhook") {
			t.Fatal("webhook entered the JWT API inventory")
		}
	}
	t.Setenv("BILLIONMAIL_OKWHIP_W1_ENABLED", "false")
	off, err := authz.FromControllers(Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range routes {
		if off.Contains(e.Method, e.Path) {
			t.Fatalf("cloud route bound without W1: %+v", e)
		}
	}
}
