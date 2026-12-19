package routes

import (
	"billionmail-core/internal/service/okwhip/authz"
	"testing"

	"github.com/gogf/gf/v2/net/ghttp"
)

func TestUMMainRoutesContainOnlyProtectedOwnerManagement(t *testing.T) {
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_MCP_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED"} {
		t.Setenv(flag, "true")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_BM1_ENABLED", "false")
	controllers := Controllers()
	catalog, err := authz.FromControllers(controllers...)
	if err != nil {
		t.Fatal(err)
	}
	wanted := []authz.Endpoint{{Method: "GET", Path: "/api/okwhip/v1/mcp/clients"}, {Method: "POST", Path: "/api/okwhip/v1/mcp/issue"}, {Method: "POST", Path: "/api/okwhip/v1/mcp/revoke"}}
	for _, endpoint := range wanted {
		if !catalog.Contains(endpoint.Method, endpoint.Path) || authz.Exempt(endpoint.Method, endpoint.Path) || authz.LegacyExempt(endpoint.Path) || authz.IsReadonly(endpoint.Method, endpoint.Path) {
			t.Fatal("owner management route became public or readonly")
		}
	}
	for _, endpoint := range []authz.Endpoint{{Method: "GET", Path: "/api/okwhip/agent/v1/catalog"}, {Method: "POST", Path: "/api/okwhip/agent/v1/call"}, {Method: "POST", Path: "/api/okwhip/mcp"}} {
		if catalog.Contains(endpoint.Method, endpoint.Path) || authz.Exempt(endpoint.Method, endpoint.Path) || authz.LegacyExempt(endpoint.Path) {
			t.Fatal("private agent transport entered main API inventory")
		}
	}
	server := catalogServer(t)
	server.Group("/api", func(group *ghttp.RouterGroup) { group.Bind(controllers...) })
	startCatalogServer(t, server)
	bound := map[authz.Endpoint]int{}
	for _, route := range server.GetRoutes() {
		if route.IsServiceHandler {
			bound[authz.Endpoint{Method: route.Method, Path: route.Route}]++
		}
	}
	if len(bound) != baselineAPIEndpointCount+5+3 || len(catalog) != baselineAPIEndpointCount+5+3 {
		t.Fatal("expected the baseline plus five U1 and three UM routes")
	}
	for _, endpoint := range wanted {
		if bound[endpoint] != 1 {
			t.Fatal("owner actual route absent or duplicated")
		}
	}
	t.Setenv("BILLIONMAIL_OKWHIP_MCP_ENABLED", "false")
	off, err := authz.FromControllers(Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range wanted {
		if off.Contains(endpoint.Method, endpoint.Path) {
			t.Fatal("default-off management route remained registered")
		}
	}
}
