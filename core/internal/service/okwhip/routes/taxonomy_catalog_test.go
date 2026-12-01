package routes

import (
	"billionmail-core/internal/service/okwhip/authz"
	"testing"
)

func TestTaxonomyRoutesRemainFeatureGatedAndProtected(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "false")
	off, err := authz.FromControllers(Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "true")
	on, err := authz.FromControllers(Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	for _, operation := range []string{"list", "save", "archive"} {
		path := "/api/okwhip/v1/sourcing/labels/" + operation
		if off.Contains("POST", path) || !on.Contains("POST", path) || on.Contains("GET", path) || authz.Exempt("POST", path) || authz.LegacyExempt(path) || authz.IsReadonly("POST", path) {
			t.Fatal("taxonomy route escaped owner policy", path)
		}
	}
}
