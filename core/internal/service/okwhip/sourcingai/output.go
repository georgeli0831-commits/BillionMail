package sourcingai

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingweb"
	"billionmail-core/internal/service/okwhip/strictjson"
	"net/url"
	"strings"
	"time"
)

type modelFinding struct {
	Field     string `json:"field"`
	Value     string `json:"value"`
	Label     string `json:"label"`
	Quote     string `json:"quote"`
	SourceURL string `json:"source_url"`
}
type modelOutput struct {
	Findings []modelFinding `json:"findings"`
}

var companyTypeValues = []string{"importer", "distributor_wholesale", "foodservice_supplier", "bakery", "cafe", "restaurant_group", "dairy_dessert", "other_food", "unknown"}
var entityRoleValues = []string{"buyer", "forwarder", "broker", "unknown"}

func validateOutput(raw string, pages []sourcingweb.Page) ([]Finding, error) {
	return validateOutputForTarget(raw, pages, "", "")
}

func validateOutputForTarget(raw string, pages []sourcingweb.Page, target, domain string) ([]Finding, error) {
	// Strict callers retain the source/quote/fact error ordering.
	validated, err := validateOutputWithMode(raw, pages, target, domain, false)
	return validated.Findings, err
}

func validateOutputDetailedForTarget(raw string, pages []sourcingweb.Page, target, domain string) (validatedOutput, error) {
	return validateOutputWithMode(raw, pages, target, domain, true)
}

func validateOutputWithMode(raw string, pages []sourcingweb.Page, target, domain string, partial bool) (validatedOutput, error) {
	var output modelOutput
	if len(raw) > 64<<10 {
		return validatedOutput{}, invalidOutput(OutputSize)
	}
	if strictjson.DecodeNested([]byte(raw), &output) != nil {
		return validatedOutput{}, invalidOutput(diagnoseOutputJSON([]byte(raw)))
	}
	if len(output.Findings) > 8 {
		return validatedOutput{}, invalidOutput(OutputFindingLimit)
	}
	sources := map[string]sourcingweb.Page{}
	for _, page := range pages {
		sources[page.SourceURL] = page
	}
	seen := map[string]bool{}
	allowed := []string{"company_type", "entity_role", "industry", "products", "email", "food_fit_reason", "purchase_signal_reason"}
	if target == targetWhatsApp {
		allowed = append(allowed, "phone", "whatsapp_url")
	}
	// Reject structural violations for the entire response before considering
	// any per-item semantic warning. No finding is applied during validation.
	for _, item := range output.Findings {
		if !includes(allowed, item.Field) {
			return validatedOutput{}, invalidOutput(OutputField)
		}
		if seen[item.Field] {
			return validatedOutput{}, invalidOutput(OutputDuplicateField)
		}
		if !bounded(item.Value, 0, 1000) {
			return validatedOutput{}, invalidOutput(OutputValueBounds)
		}
		if !bounded(item.Quote, 0, 1000) {
			return validatedOutput{}, invalidOutput(OutputQuoteBounds)
		}
		if !includes([]string{"fact", "inference", "unknown"}, item.Label) {
			return validatedOutput{}, invalidOutput(OutputLabel)
		}
		if (item.Field == "phone" || item.Field == "whatsapp_url") && item.Label != "fact" {
			return validatedOutput{}, invalidOutput(OutputContactLabel)
		}
		if partial {
			// A separable source/quote error must never mask a field contract
			// that requires rejecting the whole response.
			if err := validateFieldContract(item); err != nil {
				return validatedOutput{}, err
			}
		}
		seen[item.Field] = true
	}
	result := validatedOutput{Findings: []Finding{}, Warnings: []OutputWarning{}}
	usable := 0
	var firstRejected error
	for _, item := range output.Findings {
		if item.Label == "unknown" {
			result.Findings = append(result.Findings, Finding{Field: item.Field, Label: "unknown", BasisEvidenceIDs: []int64{}})
			continue
		}
		finding, err := validateFindingSemantics(item, sources, domain)
		if err != nil {
			reason := outputErrorReason(err)
			if !partial || !separableOutputError(reason) {
				return validatedOutput{}, err
			}
			result.Warnings = mergeOutputWarnings(result.Warnings, []OutputWarning{{Field: OutputWarningField(item.Field), Reason: reason}})
			if firstRejected == nil {
				firstRejected = err
			}
			continue
		}
		result.Findings = append(result.Findings, finding)
		usable++
	}
	if firstRejected != nil && usable == 0 {
		result.Findings = nil
		return result, firstRejected
	}
	return result, nil
}

func validateFindingSemantics(item modelFinding, sources map[string]sourcingweb.Page, domain string) (Finding, error) {
	finding := Finding{Field: item.Field, Value: item.Value, Label: item.Label, Quote: item.Quote, SourceURL: item.SourceURL, BasisEvidenceIDs: []int64{}}
	contact := item.Field == "phone" || item.Field == "whatsapp_url"
	page, ok := sources[item.SourceURL]
	if !ok {
		return Finding{}, invalidOutput(OutputSource)
	}
	if item.Quote == "" {
		return Finding{}, invalidOutput(OutputQuoteEmpty)
	}
	if item.Value == "" {
		return Finding{}, invalidOutput(OutputValueEmpty)
	}
	if !strings.Contains(page.Text, item.Quote) {
		return Finding{}, invalidOutput(OutputQuoteNotVerbatim)
	}
	finding.RetrievedAt = page.RetrievedAt
	if contact {
		if !strings.Contains(item.Quote, item.Value) {
			return Finding{}, invalidOutput(OutputContactQuote)
		}
		if !contactCompanySite(item.SourceURL, domain) {
			return Finding{}, invalidOutput(OutputContactSource)
		}
		if page.RetrievedAt <= 0 || page.RetrievedAt > time.Now().Add(5*time.Minute).Unix() {
			return Finding{}, invalidOutput(OutputContactTime)
		}
		if !validContactValue(item.Field, item.Value) {
			return Finding{}, invalidOutput(OutputContactValue)
		}
	}
	if item.Label == "fact" && !strings.Contains(strings.ToLower(item.Quote), strings.ToLower(item.Value)) {
		return Finding{}, invalidOutput(OutputFactNotVerbatim)
	}
	if err := validateFieldContract(item); err != nil {
		return Finding{}, err
	}
	return finding, nil
}

func validateFieldContract(item modelFinding) error {
	if item.Label == "unknown" {
		return nil // Unknown is discarded into the existing empty representation.
	}
	if includes([]string{"company_type", "entity_role", "food_fit_reason", "purchase_signal_reason"}, item.Field) && item.Label != "inference" {
		return invalidOutput(OutputInferenceLabel)
	}
	if item.Field == "company_type" && !includes(companyTypeValues, item.Value) {
		return invalidOutput(OutputCompanyType)
	}
	if item.Field == "entity_role" && !includes(entityRoleValues, item.Value) {
		return invalidOutput(OutputEntityRole)
	}
	if item.Field == "email" && item.Label != "fact" {
		return invalidOutput(OutputEmailLabel)
	}
	return nil
}

func companySite(raw, domain string) bool {
	u, err := url.Parse(raw)
	if err != nil || domain == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	domain = strings.ToLower(domain)
	return host == domain || strings.HasSuffix(host, "."+domain)
}

func sameEvidence(detail sourcing.CompanyDetail, input sourcing.EvidenceInput) int64 {
	for _, entry := range detail.Evidence {
		if entry.Field == input.Field && entry.Value == input.Value && entry.Label == input.Label && entry.SourceURL == input.SourceURL && entry.Excerpt == input.Excerpt {
			return entry.ID
		}
	}
	return 0
}

// Seven supported fields form a bounded result, even when three source pages
// repeat unknowns. Prior successful discoveries are not replaced by unknown.
func mergeFinding(values []Finding, next Finding) []Finding {
	for index, current := range values {
		if current.Field == next.Field {
			if current.Label == "unknown" || next.Label != "unknown" {
				values[index] = next
			}
			return values
		}
	}
	return append(values, next)
}
