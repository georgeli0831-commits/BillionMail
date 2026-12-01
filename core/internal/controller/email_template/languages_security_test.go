package email_template_test

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/routes"
	"testing"
)

func TestLanguageRoutesUseExistingAdministratorProtection(t *testing.T) {
	catalog, err := authz.FromControllers(routes.Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []authz.Endpoint{{Method: "GET", Path: "/api/email_template/languages"}, {Method: "GET", Path: "/api/email_template/translation_status"}, {Method: "GET", Path: "/api/email_template/translation_models"}, {Method: "POST", Path: "/api/email_template/translate"}} {
		if !catalog.Contains(endpoint.Method, endpoint.Path) || authz.Exempt(endpoint.Method, endpoint.Path) || authz.IsReadonly(endpoint.Method, endpoint.Path) {
			t.Fatal("language route escaped admin protection", endpoint)
		}
	}
}
