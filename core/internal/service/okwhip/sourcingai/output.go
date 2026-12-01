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
	var output modelOutput
	if len(raw) > 64<<10 {
		return nil, invalidOutput(OutputSize)
	}
	if strictjson.DecodeNested([]byte(raw), &output) != nil {
		return nil, invalidOutput(diagnoseOutputJSON([]byte(raw)))
	}
	if len(output.Findings) > 8 {
		return nil, invalidOutput(OutputFindingLimit)
	}
	sources := map[string]sourcingweb.Page{}
	for _, page := range pages {
		sources[page.SourceURL] = page
	}
	findings := []Finding{}
	seen := map[string]bool{}
	allowed := []string{"company_type", "entity_role", "industry", "products", "email", "food_fit_reason", "purchase_signal_reason"}
	if target == targetWhatsApp {
		allowed = append(allowed, "phone", "whatsapp_url")
	}
	for _, item := range output.Findings {
		if !includes(allowed, item.Field) {
			return nil, invalidOutput(OutputField)
		}
		if seen[item.Field] {
			return nil, invalidOutput(OutputDuplicateField)
		}
		if !bounded(item.Value, 0, 1000) {
			return nil, invalidOutput(OutputValueBounds)
		}
		if !bounded(item.Quote, 0, 1000) {
			return nil, invalidOutput(OutputQuoteBounds)
		}
		if !includes([]string{"fact", "inference", "unknown"}, item.Label) {
			return nil, invalidOutput(OutputLabel)
		}
		seen[item.Field] = true
		contact := item.Field == "phone" || item.Field == "whatsapp_url"
		if contact && item.Label != "fact" {
			return nil, invalidOutput(OutputContactLabel)
		}
		if item.Label == "unknown" {
			// Unknown carries no evidence. Discard model-supplied placeholders,
			// quotes and URLs instead of losing unrelated, strictly valid facts.
			findings = append(findings, Finding{Field: item.Field, Label: "unknown", BasisEvidenceIDs: []int64{}})
			continue
		}
		finding := Finding{Field: item.Field, Value: item.Value, Label: item.Label, Quote: item.Quote, SourceURL: item.SourceURL, BasisEvidenceIDs: []int64{}}
		page, ok := sources[item.SourceURL]
		if !ok {
			return nil, invalidOutput(OutputSource)
		}
		if item.Quote == "" {
			return nil, invalidOutput(OutputQuoteEmpty)
		}
		if item.Value == "" {
			return nil, invalidOutput(OutputValueEmpty)
		}
		if !strings.Contains(page.Text, item.Quote) {
			return nil, invalidOutput(OutputQuoteNotVerbatim)
		}
		finding.RetrievedAt = page.RetrievedAt
		if contact {
			if !strings.Contains(item.Quote, item.Value) {
				return nil, invalidOutput(OutputContactQuote)
			}
			if !contactCompanySite(item.SourceURL, domain) {
				return nil, invalidOutput(OutputContactSource)
			}
			if page.RetrievedAt <= 0 || page.RetrievedAt > time.Now().Add(5*time.Minute).Unix() {
				return nil, invalidOutput(OutputContactTime)
			}
			if !validContactValue(item.Field, item.Value) {
				return nil, invalidOutput(OutputContactValue)
			}
		}
		if item.Label == "fact" && !strings.Contains(strings.ToLower(item.Quote), strings.ToLower(item.Value)) {
			return nil, invalidOutput(OutputFactNotVerbatim)
		}
		if includes([]string{"company_type", "entity_role", "food_fit_reason", "purchase_signal_reason"}, item.Field) && item.Label != "inference" {
			return nil, invalidOutput(OutputInferenceLabel)
		}
		if item.Field == "company_type" && !includes(companyTypeValues, item.Value) {
			return nil, invalidOutput(OutputCompanyType)
		}
		if item.Field == "entity_role" && !includes(entityRoleValues, item.Value) {
			return nil, invalidOutput(OutputEntityRole)
		}
		if item.Field == "email" && item.Label != "fact" {
			return nil, invalidOutput(OutputEmailLabel)
		}
		findings = append(findings, finding)
	}
	return findings, nil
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
