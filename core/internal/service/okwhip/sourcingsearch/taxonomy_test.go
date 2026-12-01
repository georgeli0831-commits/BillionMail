package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"testing"
)

func TestCustomTypeActualStoredSearchAndProviderUnsupported(t *testing.T) {
	search, data, strategy := fixture(t)
	inputCompany := sourcing.CompanyInput{Name: "Synthetic custom food buyer", Domain: "custom.example.invalid", Country: "US", EntityRole: "buyer", CompanyType: "unknown", CompanyTypeLabel: "Specialist culinary wholesaler", Industry: "Culinary equipment", Products: []string{"Cream dispensers"}}
	detail, err := data.CreateCompany(context.Background(), strategy.ID, strategy.Version, inputCompany, actor("taxonomy-search-company"))
	if err != nil {
		t.Fatal(err)
	}
	request := input(strategy, 20)
	request.Filters.SchemaVersion = 2
	request.Filters.CompanyTypeLabels = []string{"Ｓｐｅｃｉａｌｉｓｔ culinary wholesaler"}
	request.Filters.Industries = []string{"Culinary equipment"}
	request.Filters.Purchase.Products = []string{"Cream dispensers"}
	result, err := search.Start(context.Background(), request, actor("taxonomy-search-run"))
	if err != nil || len(result.Hits) != 1 || result.Hits[0].CompanyID != detail.Company.ID || result.Hits[0].CompanyTypeLabel != inputCompany.CompanyTypeLabel {
		t.Fatalf("actual custom search: %+v %v", result, err)
	}
	if !containsSource(result.Run.Applied, "company_type_labels") {
		t.Fatal("custom filter omitted from applied")
	}
	// Search engine cannot implement a recorded company classification filter.
	_, applied, unsupported := discoveryQuery(DiscoveryInput{Filters: request.Filters, Query: "synthetic", Count: 1})
	if containsSource(applied, "company_type_labels") || !containsSource(unsupported, "company_type_labels") {
		t.Fatal("provider pretended to filter custom type")
	}
	request.Filters.CompanyTypeLabels = []string{"Unrelated label"}
	request.Filters.CompanyTypes = nil
	request.Filters.Industries = nil
	request.Filters.Purchase.Products = nil
	result, err = search.Start(context.Background(), request, actor("taxonomy-search-negative"))
	if err != nil || len(result.Hits) != 0 || result.Run.Counts.Failed != 1 {
		t.Fatalf("negative custom search: %+v %v", result, err)
	}
}

func TestCustomAndStandardTypeORAndSuppression(t *testing.T) {
	f := filters()
	f.SchemaVersion = 2
	f.CompanyTypes = []string{"bakery"}
	f.CompanyTypeLabels = []string{"Specialist"}
	r := record{company: sourcing.Company{CompanyInput: sourcing.CompanyInput{Name: "Synthetic", EntityRole: "buyer", CompanyType: "distributor_wholesale", CompanyTypeLabel: "Specialist"}}}
	hit := evaluate(r, f, nil)
	if hit.Classification != "matched" {
		t.Fatal("OR semantics", hit)
	}
	r.company.DomainSuppressed = true
	if evaluate(r, f, nil).Classification != "excluded" {
		t.Fatal("manual label weakened suppression")
	}
	r.company.DomainSuppressed = false
	r.company.EntityRole = "unknown"
	if evaluate(r, f, nil).Classification != "unknown" {
		t.Fatal("manual label proved buyer identity")
	}
}
