package routes

import (
	"billionmail-core/internal/service/okwhip/authz"
	"strings"
	"testing"
)

func TestW2RoutesRequireExplicitCapabilityAndOwnerPolicy(t *testing.T) {
	flags := []string{"BILLIONMAIL_OKWHIP_W2_ENABLED", "BILLIONMAIL_OKWHIP_W1_ENABLED", "BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"}
	for _, missing := range append([]string{""}, flags...) {
		t.Run(missing, func(t *testing.T) {
			for _, flag := range flags {
				t.Setenv(flag, "true")
			}
			if missing != "" {
				t.Setenv(missing, "false")
			}
			catalog, err := authz.FromControllers(Controllers()...)
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			for _, e := range catalog.Endpoints() {
				if strings.HasPrefix(e.Path, "/api/okwhip/v1/whatsapp/acquisition/") {
					count++
					if e.Method != "POST" || authz.Exempt(e.Method, e.Path) || authz.LegacyExempt(e.Path) || authz.IsReadonly(e.Method, e.Path) {
						t.Fatal("unsafe acquisition route", e)
					}
				}
			}
			if missing == "" && count != 4 || missing != "" && count != 0 {
				t.Fatal("default/dependency route leak", count)
			}
		})
	}
}
