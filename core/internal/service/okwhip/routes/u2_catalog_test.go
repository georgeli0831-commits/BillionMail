package routes

import (
	"fmt"
	"strconv"
	"testing"

	"billionmail-core/internal/service/okwhip/authz"
	"github.com/gogf/gf/v2/net/ghttp"
)

func assertPublicUnsubscribeRoute(t *testing.T, catalog authz.Catalog) {
	t.Helper()
	const path = "/api/okwhip/unsubscribe"
	for _, method := range []string{"GET", "POST"} {
		if !catalog.Contains(method, path) || !authz.Exempt(method, path) || !authz.LegacyExempt(path) || authz.IsReadonly(method, path) {
			t.Fatalf("public unsubscribe missing exact method %s", method)
		}
		for _, extra := range []string{path + "/", path + "/extra", "/api/okwhip/unsubscribes"} {
			if catalog.Contains(method, extra) || authz.Exempt(method, extra) || authz.LegacyExempt(extra) {
				t.Fatalf("public unsubscribe prefix exemption: %s %s", method, extra)
			}
		}
	}
	for _, method := range []string{"PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"} {
		if catalog.Contains(method, path) || authz.Exempt(method, path) {
			t.Fatalf("public unsubscribe wrong-method route/exemption: %s", method)
		}
	}
}

func TestU2PublicActualRoutesArePermanentAcrossFlags(t *testing.T) {
	for _, bm1 := range []bool{false, true} {
		for _, bm4 := range []bool{false, true} {
			for _, u1 := range []bool{false, true} {
				for _, u2 := range []bool{false, true} {
					t.Run(fmt.Sprintf("BM1=%t/BM4=%t/U1=%t/U2=%t", bm1, bm4, u1, u2), func(t *testing.T) {
						t.Setenv("BILLIONMAIL_OKWHIP_BM1_ENABLED", strconv.FormatBool(bm1))
						t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", strconv.FormatBool(bm4))
						t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", strconv.FormatBool(u1))
						t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", strconv.FormatBool(u2))
						controllers := Controllers()
						assertBaselineControllers(t, controllers, bm1, u1)
						catalog, err := authz.FromControllers(controllers...)
						if err != nil {
							t.Fatal(err)
						}
						assertPublicUnsubscribeRoute(t, catalog)
						server := catalogServer(t)
						server.Group("/api", func(group *ghttp.RouterGroup) { group.Bind(controllers...) })
						startCatalogServer(t, server)
						counts := map[string]int{}
						total := 0
						for _, route := range server.GetRoutes() {
							if !route.IsServiceHandler {
								continue
							}
							total++
							if route.Route == "/api/okwhip/unsubscribe" {
								counts[route.Method]++
							}
						}
						if len(counts) != 2 || counts["GET"] != 1 || counts["POST"] != 1 {
							t.Fatal("permanent actual GET/POST bindings changed", counts)
						}
						// Fixed inventory: 210 baseline (including four protected local AI operations),
						// plus one optional BM1 and five optional U1 endpoints.
						wantCount := baselineAPIEndpointCount
						if bm1 {
							wantCount++
						}
						if u1 {
							wantCount += 5
						}
						if total != wantCount || len(catalog) != wantCount {
							t.Fatalf("route count: bound=%d catalog=%d want=%d", total, len(catalog), wantCount)
						}
					})
				}
			}
		}
	}
}
