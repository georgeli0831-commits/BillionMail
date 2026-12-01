package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/suppression"
	"strconv"
	"strings"
)

type record struct {
	company  sourcing.Company
	evidence []sourcing.Evidence
	contacts []sourcing.Contact
}

type searchText struct {
	field    string
	value    string
	words    []string
	citation *Citation
}

type corpus struct {
	fields    []searchText
	truncated bool
}

func clip(value string, size int) string {
	runes := []rune(value)
	if len(runes) > size {
		return string(runes[:size]) + "…"
	}
	return value
}

func valueOf(company sourcing.Company, field string) string {
	switch field {
	case "name":
		return company.Name
	case "domain", "website":
		return company.Domain
	case "country":
		return company.Country
	case "state":
		return company.State
	case "entity_role":
		if company.EntityRole != "unknown" {
			return company.EntityRole
		}
	case "company_type":
		if company.CompanyType != "unknown" {
			return company.CompanyType
		}
	case "company_type_label":
		return company.CompanyTypeLabel
	case "industry":
		return company.Industry
	case "size_band":
		return company.SizeBand
	case "products":
		return strings.Join(company.Products, "; ")
	case "hs_codes":
		return strings.Join(company.HSCodes, "; ")
	case "shipment_date":
		return company.ShipmentDate
	case "shipment_count":
		return strconv.Itoa(company.ShipmentCount)
	case "notes":
		return company.Notes
	}
	return ""
}

func sourcedFact(evidence sourcing.Evidence) bool {
	return !evidence.ImportReferenceInvalid && evidence.Label == "fact" && evidence.RetrievedAt > 0 && (evidence.SourceURL != "" || evidence.ImportBatchID > 0 && evidence.ImportRow >= 2)
}

func citationOf(evidence sourcing.Evidence) Citation {
	return Citation{ID: evidence.ID, SourceURL: evidence.SourceURL, ImportBatchID: evidence.ImportBatchID, ImportRow: evidence.ImportRow, RetrievedAt: evidence.RetrievedAt}
}

func equalRecordedValue(field, left, right string) bool {
	if field == "domain" || field == "website" {
		a, firstErr := suppression.Normalize("domain", left)
		b, secondErr := suppression.Normalize("domain", right)
		return firstErr == nil && secondErr == nil && a == b
	}
	if field == "products" || field == "hs_codes" {
		split := func(value string) string {
			parts := strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ';' || r == '|' || r == '\n' || r == '；' || r == '，' })
			for index, part := range parts {
				parts[index] = strings.ToLower(strings.Join(strings.Fields(part), " "))
			}
			return strings.Join(parts, "\x00")
		}
		return split(left) == split(right)
	}
	return strings.EqualFold(strings.TrimSpace(left), strings.TrimSpace(right))
}

func (r record) citation(field, value string) *Citation {
	if field == "website" {
		field = "domain"
	}
	for _, evidence := range r.evidence {
		if evidence.Field == field && sourcedFact(evidence) && equalRecordedValue(field, evidence.Value, value) {
			citation := citationOf(evidence)
			return &citation
		}
	}
	return nil
}

func (r record) text() corpus {
	result := corpus{fields: []searchText{}}
	remaining := 8000
	appendText := func(field, value string, citation *Citation) {
		if value == "" {
			return
		}
		if remaining <= 0 {
			result.truncated = true
			return
		}
		runes := []rune(value)
		if len(runes) > remaining {
			value = string(runes[:remaining])
			result.truncated = true
		}
		remaining -= len([]rune(value))
		result.fields = append(result.fields, searchText{field: field, value: value, words: tokens(value), citation: citation})
	}
	for _, field := range []string{"name", "domain", "country", "state", "company_type", "company_type_label", "industry", "products", "hs_codes", "notes", "entity_role", "size_band", "shipment_date"} {
		value := valueOf(r.company, field)
		appendText(field, value, r.citation(field, value))
	}
	for _, evidence := range r.evidence {
		if sourcedFact(evidence) {
			citation := citationOf(evidence)
			appendText("evidence."+evidence.Field, evidence.Value, &citation)
		}
	}
	return result
}
