package routes

import (
	"billionmail-core/internal/service/okwhip/authz"
	"testing"

	"github.com/gogf/gf/v2/net/ghttp"
)

func TestAIActualRoutesDefaultOffAndOwnerProtected(t *testing.T) {
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(flag, "true")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U5_ENABLED", "false")
	off, err := authz.FromControllers(Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U5_ENABLED", "true")
	controllers := Controllers()
	catalog, err := authz.FromControllers(controllers...)
	if err != nil {
		t.Fatal(err)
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
	for _, action := range []string{"start", "get", "result", "cancel", "metadata"} {
		path := "/api/okwhip/v1/sourcing/ai/" + action
		endpoint := authz.Endpoint{Method: "POST", Path: path}
		if off.Contains("POST", path) || !catalog.Contains("POST", path) || bound[endpoint] != 1 || authz.Exempt("POST", path) || authz.LegacyExempt(path) || authz.IsReadonly("POST", path) || catalog.Contains("GET", path) {
			t.Fatalf("AI route registration or owner policy invalid: %s", path)
		}
	}
	if len(catalog) != len(off)+5 {
		t.Fatal("AI added unexpected routes")
	}
}
