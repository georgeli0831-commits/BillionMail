package routes

import (
	"billionmail-core/internal/service/okwhip/authz"
	"strconv"
	"testing"
)

func TestU1ControllerIsIndependentProtectedAndExact(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	for _, bm1 := range []bool{false, true} {
		for _, u1 := range []bool{false, true} {
			t.Setenv("BILLIONMAIL_OKWHIP_BM1_ENABLED", strconv.FormatBool(bm1))
			t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", strconv.FormatBool(u1))
			catalog, err := authz.FromControllers(Controllers()...)
			if err != nil {
				t.Fatal(err)
			}
			for _, endpoint := range []authz.Endpoint{
				{Method: "GET", Path: "/api/okwhip/v1/suppressions/list"},
				{Method: "POST", Path: "/api/okwhip/v1/suppressions/add"},
				{Method: "POST", Path: "/api/okwhip/v1/suppressions/check"},
				{Method: "POST", Path: "/api/okwhip/v1/suppressions/remove"},
				{Method: "POST", Path: "/api/okwhip/v1/suppressions/import_d1"},
			} {
				if catalog.Contains(endpoint.Method, endpoint.Path) != u1 || authz.Exempt(endpoint.Method, endpoint.Path) || authz.LegacyExempt(endpoint.Path) || authz.IsReadonly(endpoint.Method, endpoint.Path) {
					t.Fatalf("BM1=%t/U1=%t: incorrect policy %+v", bm1, u1, endpoint)
				}
				if catalog.Contains(endpoint.Method, endpoint.Path+"/extra") {
					t.Fatal("non-exact suppression endpoint present")
				}
			}
		}
	}
}
