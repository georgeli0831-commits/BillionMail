package sourcingsearch

import "billionmail-core/internal/service/okwhip/sourcing"

// EvaluateCompany lets research jobs apply the exact imported-pool filter
// semantics to their current, server-read company detail. It performs no I/O,
// changes no candidate and does not require the public search feature enabled.
// Scores/inferences never replace the recorded values used by these filters.
func EvaluateCompany(detail sourcing.CompanyDetail, filters sourcing.Filters, required []string) (Hit, []string, []string, error) {
	filters = normalizeFilters(filters)
	if err := sourcing.ValidateFilters(filters); err != nil {
		return Hit{}, nil, nil, err
	}
	hit := evaluate(record{company: detail.Company, evidence: detail.Evidence, contacts: detail.Contacts}, filters, required)
	applied, unsupported := applied(filters)
	return hit, applied, unsupported, nil
}
