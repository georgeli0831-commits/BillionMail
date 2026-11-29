package routes

import (
	"billionmail-core/internal/service/okwhip/authz"
	"strings"
	"testing"
)

func TestW1RoutesOptInExactAndAdministratorOnly(t *testing.T) {
	for _, enabled := range []string{"false", "true"} {
		t.Run(enabled, func(t *testing.T) {
			for _, flag := range []string{"BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
				t.Setenv(flag, "true")
			}
			t.Setenv("BILLIONMAIL_OKWHIP_W1_ENABLED", enabled)
			catalog, err := authz.FromControllers(Controllers()...)
			if err != nil {
				t.Fatal(err)
			}
			found := 0
			for _, endpoint := range catalog.Endpoints() {
				if !strings.HasPrefix(endpoint.Path, "/api/okwhip/v1/whatsapp/") {
					continue
				}
				found++
				if endpoint.Method != "POST" || authz.Exempt(endpoint.Method, endpoint.Path) || authz.IsReadonly(endpoint.Method, endpoint.Path) {
					t.Fatal("unsafe W1 endpoint", endpoint)
				}
			}
			if enabled == "true" && found != 14 || enabled == "false" && found != 0 {
				t.Fatalf("unexpected W1 route count %d", found)
			}
		})
	}
}
