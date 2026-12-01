package routes

import (
	"billionmail-core/internal/service/okwhip/authz"
	"strings"
	"testing"
)

// Okwhip modification, 2026-12-01: customer data audit routes are JWT
// protected, never public, never readonly (so no MCP read-only or draft scope
// reaches them).
func TestCustomerAuditRoutesAreProtected(t *testing.T) {
	catalog, err := authz.FromControllers(Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	routes := []authz.Endpoint{
		{Method: "GET", Path: "/api/okwhip/customer-audit/overview"}, {Method: "POST", Path: "/api/okwhip/customer-audit/runs/create"},
		{Method: "POST", Path: "/api/okwhip/customer-audit/runs/step"}, {Method: "POST", Path: "/api/okwhip/customer-audit/runs/cancel"},
		{Method: "GET", Path: "/api/okwhip/customer-audit/runs/get"}, {Method: "GET", Path: "/api/okwhip/customer-audit/findings"},
		{Method: "POST", Path: "/api/okwhip/customer-audit/findings/decide"}, {Method: "POST", Path: "/api/okwhip/customer-audit/findings/ai"},
		{Method: "POST", Path: "/api/okwhip/customer-audit/runs/auto-clean"}, {Method: "POST", Path: "/api/okwhip/customer-audit/actions/undo"},
		{Method: "POST", Path: "/api/okwhip/customer-audit/runs/ai-budget"},
	}
	for _, e := range routes {
		if !catalog.Contains(e.Method, e.Path) || authz.Exempt(e.Method, e.Path) || authz.LegacyExempt(e.Path) || authz.IsReadonly(e.Method, e.Path) {
			t.Fatalf("audit route missing or became public/readonly: %+v", e)
		}
	}
	count := 0
	for e := range catalog {
		if strings.HasPrefix(e.Path, "/api/okwhip/customer-audit/") {
			count++
		}
	}
	if count != len(routes) {
		t.Fatalf("unexpected audit routes: %d", count)
	}
}
