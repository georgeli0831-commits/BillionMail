package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"testing"
)

func TestEvaluateCompanyUsesKeywordParametersAndUnknownEvidence(t *testing.T) {
	f := filters()
	f.IncludeAll = []sourcing.Keyword{{Term: "bakery", Match: "exact"}}
	f.Countries = []string{"US"}
	detail := sourcing.CompanyDetail{Company: sourcing.Company{CompanyInput: sourcing.CompanyInput{Name: "Synthetic bakery", Country: "US", EntityRole: "buyer", CompanyType: "unknown"}}}
	hit, applied, unsupported, err := EvaluateCompany(detail, f, nil)
	if err != nil || hit.Classification != "matched" || len(applied) < 6 || len(unsupported) != 0 {
		t.Fatal("recorded keyword/country conditions not applied")
	}
	f.CompanyTypes = []string{"bakery"}
	hit, _, _, err = EvaluateCompany(detail, f, nil)
	if err != nil || hit.Classification != "unknown" {
		t.Fatal("missing company type treated as match/failure")
	}
	f.Purchase.From, f.Purchase.MinShipments = "2026-01-01", 5
	_, _, unsupported, err = EvaluateCompany(detail, f, nil)
	if err != nil || len(unsupported) != 1 || unsupported[0] != "purchase.min_shipments_in_window" {
		t.Fatal("unavailable purchase-window count claimed supported")
	}
	detail.Company.DomainSuppressed = true
	hit, _, _, err = EvaluateCompany(detail, f, nil)
	if err != nil || hit.Classification != "excluded" {
		t.Fatal("suppression did not take precedence over unknown filters")
	}
}
