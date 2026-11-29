package sourcingsearch

import "billionmail-core/internal/service/okwhip/sourcing"

// EvaluateWhatsAppCompany shares every strict keyword and parameter rule with
// email sourcing. An individual mailbox opt-out is not a WhatsApp opt-out.
// Keep mailbox suppression flags for explicit email-availability conditions;
// company/domain exclusion, non-buyers and misuse still exclude the company.
func EvaluateWhatsAppCompany(detail sourcing.CompanyDetail, filters sourcing.Filters, required []string) (Hit, []string, []string, error) {
	filters = normalizeFilters(filters)
	if err := sourcing.ValidateFilters(filters); err != nil {
		return Hit{}, nil, nil, err
	}
	hit := evaluateWithEmailPolicy(record{company: detail.Company, evidence: detail.Evidence, contacts: detail.Contacts}, filters, required, false)
	used, unsupported := applied(filters)
	return hit, used, unsupported, nil
}
