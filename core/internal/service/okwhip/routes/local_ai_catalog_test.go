package routes

import (
	"context"
	"strconv"
	"testing"

	"billionmail-core/internal/service/okwhip/authz"
)

// 204 original endpoints + two permanent U2 methods + four explicit local AI
// operations. Controller/service gates keep local-only operations unavailable
// outside the separate profile; registration never makes them public.
// 210 original/okwhip routes + 12 unified sign-in routes (2026-11-30)
// + POST /api/askai/supplier/discover_models (#40, protected)
// + GET/POST optional sign-in settings (2026-12-01, admin only)
// + 4 email template language routes (2026-12-01, admin only)
// + GET/POST HTTPS email provider settings (2026-12-01, admin only)
// + 10 customer data audit routes (2026-12-01, admin only).
const baselineAPIEndpointCount = 242

var localAIEndpoints = []authz.Endpoint{
	{Method: "POST", Path: "/api/askai/supplier/generate_test"},
	{Method: "POST", Path: "/api/askai/local_search/get_config"},
	{Method: "POST", Path: "/api/askai/local_search/set_config"},
	{Method: "POST", Path: "/api/askai/local_search/preview"},
}

func assertLocalAIProtectedRoutes(t *testing.T, catalog authz.Catalog) {
	t.Helper()
	for _, endpoint := range localAIEndpoints {
		if !catalog.Contains(endpoint.Method, endpoint.Path) || authz.Exempt(endpoint.Method, endpoint.Path) || authz.LegacyExempt(endpoint.Path) || authz.IsReadonly(endpoint.Method, endpoint.Path) {
			t.Fatalf("local AI operation missing or became public/readonly: %+v", endpoint)
		}
		for _, method := range []string{"GET", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"} {
			if catalog.Contains(method, endpoint.Path) || authz.Exempt(method, endpoint.Path) || authz.IsReadonly(method, endpoint.Path) {
				t.Fatalf("local AI wrong-method registration or permission: %s %s", method, endpoint.Path)
			}
		}
		for _, path := range []string{endpoint.Path + "/", endpoint.Path + "/extra"} {
			if catalog.Contains(endpoint.Method, path) || authz.Exempt(endpoint.Method, path) || authz.LegacyExempt(path) {
				t.Fatalf("local AI operation acquired prefix classification: %s", path)
			}
		}
	}
}

func TestLocalAIExactProtectedCatalogAcrossProfiles(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run("local="+strconv.FormatBool(enabled), func(t *testing.T) {
			t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", strconv.FormatBool(enabled))
			catalog, err := authz.FromControllers(Controllers()...)
			if err != nil {
				t.Fatal(err)
			}
			assertLocalAIProtectedRoutes(t, catalog)
			if authz.IsAgentAction(authz.LocalAIManage) {
				t.Fatal("local credential management entered MCP action inventory")
			}
			// A profile flag alone cannot grant authority: no database/owner is
			// denied, and MCP can never use the local UI-only management action.
			for _, channel := range []string{"ui", "mcp"} {
				principal := authz.Principal{Channel: channel, AccountID: 1}
				if authz.Authorize(context.Background(), nil, principal, authz.LocalAIManage) == nil {
					t.Fatalf("local AI management lacked owner authority: %s", channel)
				}
			}
		})
	}
}
