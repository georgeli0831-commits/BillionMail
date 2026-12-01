package sourcing

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

const MaxImportBytes = 4 * 1024 * 1024

var importFields = map[string]bool{
	"name": true, "domain": true, "country": true, "state": true,
	"entity_role": true, "company_type": true, "company_type_label": true, "industry": true, "size_band": true,
	"products": true, "hs_codes": true, "shipment_date": true, "shipment_count": true,
	"notes": true, "email": true, "email_source_url": true, "contact_name": true,
	"phone": true, "phone_source_url": true, "whatsapp_url": true, "whatsapp_source_url": true,
}

var shaPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type parsedImportRow struct {
	Number  int
	Company CompanyInput
	Contact *ContactInput
	Values  map[string]string
}

func validateImport(input ImportInput, actor Actor) ([]parsedImportRow, ImportPreview, error) {
	preview := ImportPreview{Count: len(input.Rows), Samples: []ImportSample{}, Errors: []ImportRowError{}, DuplicateSuggestions: []DuplicateSuggestion{}, SuppressedRows: []int{}, ClientDeclaredSHA256: input.ClientDeclaredSHA256}
	if actor.ID <= 0 || !oneOf(actor.Source, "browser_file", "mcp_rows") || input.StrategyID <= 0 || input.StrategyVersion < 1 || !oneOf(input.SourceKind, "customs", "open_data", "trade_show", "directory", "vendor", "manual") || !bounded(input.SourceName, 1, 200) || !bounded(input.TermsNote, 1, 1000) || !input.TermsConfirmed || !bounded(input.FileName, 0, 255) || strings.ContainsAny(input.FileName, "/\\") || !validTime(input.RetrievedAt) {
		return nil, preview, invalid("invalid import provenance or rights confirmation")
	}
	if actor.Source == "browser_file" && (input.FileName == "" || !shaPattern.MatchString(input.ClientDeclaredSHA256)) || actor.Source == "mcp_rows" && (input.ClientDeclaredSHA256 != "" || input.FileName != "") {
		return nil, preview, invalid("file SHA is client declared; MCP accepts rows only")
	}
	if len(input.Columns) < 1 || len(input.Columns) > 60 || len(input.Rows) < 1 || len(input.Rows) > 1000 || len(input.Mapping) < 1 || len(input.Mapping) > len(importFields) {
		return nil, preview, invalid("import row or column limit exceeded")
	}
	for _, column := range input.Columns {
		if !bounded(column, 1, 100) {
			return nil, preview, invalid("invalid column label")
		}
	}
	if _, ok := input.Mapping["name"]; !ok {
		return nil, preview, invalid("company name mapping is required")
	}
	for field, index := range input.Mapping {
		if !importFields[field] || index < 0 || index >= len(input.Columns) {
			return nil, preview, invalid("invalid column mapping")
		}
	}
	for _, row := range input.Rows {
		if len(row) != len(input.Columns) {
			return nil, preview, invalid("row width does not match columns")
		}
		for _, value := range row {
			if !bounded(value, 0, 2000) {
				return nil, preview, invalid("cell length or encoding exceeds limit")
			}
		}
	}
	payload, err := json.Marshal(input)
	if err != nil || len(payload) > MaxImportBytes {
		return nil, preview, invalid("canonical import exceeds four MiB")
	}
	preview.CanonicalPayloadSHA256 = payloadHash(input)
	parsed := make([]parsedImportRow, 0, len(input.Rows))
	for index, row := range input.Rows {
		entry, err := parseImportRow(input.Mapping, row, index+2, input.SourceKind)
		if err != nil {
			// Bounded row numbers and codes only, never arbitrary cell values.
			preview.ErrorsTotal++
			if len(preview.Errors) < 100 {
				preview.Errors = append(preview.Errors, ImportRowError{Row: index + 2, Code: "invalid_row_fields"})
			}
			preview.ErrorsTruncated = preview.ErrorsTotal > len(preview.Errors)
			continue
		}
		parsed = append(parsed, entry)
		if len(preview.Samples) < 20 {
			sample := ImportSample{Row: entry.Number, Company: entry.Company}
			if entry.Contact != nil {
				sample.Email = entry.Contact.Email
			}
			preview.Samples = append(preview.Samples, sample)
		}
	}
	return parsed, preview, nil
}

func splitValues(value string) []string {
	result := []string{}
	for _, part := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ';' || r == '|' || r == '\n' || r == '；' || r == '，' }) {
		part = strings.TrimSpace(part)
		if part != "" {
			result = append(result, part)
		}
	}
	return result
}

func parseImportRow(mapping map[string]int, row []string, number int, sourceKind string) (parsedImportRow, error) {
	values := map[string]string{}
	for field, index := range mapping {
		values[field] = strings.TrimSpace(row[index])
		if (field == "phone" || field == "whatsapp_url") && values[field] != "" {
			values[field] = row[index]
		}
	}
	company := CompanyInput{Name: values["name"], Domain: values["domain"], Country: values["country"], State: values["state"], EntityRole: values["entity_role"], CompanyType: values["company_type"], CompanyTypeLabel: values["company_type_label"], Industry: values["industry"], SizeBand: values["size_band"], Products: splitValues(values["products"]), HSCodes: splitValues(values["hs_codes"]), ShipmentDate: values["shipment_date"], Notes: values["notes"]}
	if value := values["shipment_count"]; value != "" {
		number, err := strconv.Atoi(value)
		if err != nil {
			return parsedImportRow{}, invalid("invalid shipment count")
		}
		company.ShipmentCount = number
	}
	company, err := validateCompany(company)
	if err != nil {
		return parsedImportRow{}, err
	}
	entry := parsedImportRow{Number: number, Company: company, Values: values}
	if err := validateImportChannels(values); err != nil {
		return parsedImportRow{}, err
	}
	if values["email"] != "" {
		kind := "owner_entered"
		if sourceKind == "vendor" {
			kind = "vendor"
		}
		contact, err := validateContact(ContactInput{Name: values["contact_name"], Email: values["email"], EmailSourceURL: values["email_source_url"], EmailSourceKind: kind, VerificationStatus: "none"})
		if err != nil {
			return parsedImportRow{}, err
		}
		entry.Contact = &contact
	}
	return entry, nil
}
