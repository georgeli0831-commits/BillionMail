package sourcingsearch

import "billionmail-core/internal/service/okwhip/sourcing"

// Standard codes and custom labels form one OR criterion. Missing label data
// stays unknown; a label never proves buyer identity or contact permission.
func companyTypeCondition(r record, filters sourcing.Filters) *Condition {
	var items []Condition
	if len(filters.CompanyTypes) > 0 {
		items = append(items, recordFilter(r, "company_type", filters.CompanyTypes))
	}
	if len(filters.CompanyTypeLabels) > 0 {
		items = append(items, recordFilter(r, "company_type_label", filters.CompanyTypeLabels))
	}
	if len(items) == 0 {
		return nil
	}
	if len(items) == 1 {
		return &items[0]
	}
	for i := range items {
		if items[i].Status == "matched" {
			return &items[i]
		}
	}
	for i := range items {
		if items[i].Status == "unknown" {
			return &items[i]
		}
	}
	return &items[0]
}
