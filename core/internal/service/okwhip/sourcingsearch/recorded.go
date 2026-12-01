package sourcingsearch

import "billionmail-core/internal/service/okwhip/sourcing"

// RecordedFilters are the D4 conditions that compare only a company's own
// recorded fields. Keywords, website/public email availability, evidence
// completeness, purchase dates and shipment counts also read evidence or
// contacts and are not part of it. Other modules (the customer audit scope) reuse them through
// RecordedStatus so the comparison is exactly the one the search applies.
type RecordedFilters struct {
	Countries         []string `json:"countries,omitempty"`
	States            []string `json:"states,omitempty"`
	CompanyTypes      []string `json:"company_types,omitempty"`
	CompanyTypeLabels []string `json:"company_type_labels,omitempty"`
	Industries        []string `json:"industries,omitempty"`
	SizeBands         []string `json:"size_bands,omitempty"`
	Products          []string `json:"products,omitempty"`
	HSCodes           []string `json:"hs_codes,omitempty"`
}

// Empty reports whether no recorded-field condition is set.
func (f RecordedFilters) Empty() bool {
	return len(f.Countries)+len(f.States)+len(f.CompanyTypes)+len(f.CompanyTypeLabels)+len(f.Industries)+len(f.SizeBands)+len(f.Products)+len(f.HSCodes) == 0
}

// RecordedStatus evaluates country, company type (standard code or custom
// label as one OR criterion), industry and purchase products with the search's
// own comparisons. It returns "failed" when any condition fails, "unknown"
// when none fails but a field is not recorded, and "matched" otherwise.
func RecordedStatus(company sourcing.CompanyInput, f RecordedFilters) string {
	r := record{company: sourcing.Company{CompanyInput: company}}
	filters := sourcing.Filters{CompanyTypes: f.CompanyTypes, CompanyTypeLabels: f.CompanyTypeLabels,
		Purchase: sourcing.PurchaseFilters{Products: f.Products, HSCodes: f.HSCodes}}
	items := []Condition{}
	for _, input := range []struct {
		field  string
		values []string
	}{{"country", f.Countries}, {"state", f.States}, {"industry", f.Industries}, {"size_band", f.SizeBands}} {
		if len(input.values) > 0 {
			items = append(items, recordFilter(r, input.field, input.values))
		}
	}
	if item := companyTypeCondition(r, filters); item != nil {
		items = append(items, *item)
	}
	items = append(items, purchaseConditions(r, filters.Purchase)...)
	status := "matched"
	for _, item := range items {
		if item.Status == "failed" {
			return "failed"
		}
		if item.Status == "unknown" {
			status = "unknown"
		}
	}
	return status
}
