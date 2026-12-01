package sourcing

import (
	"billionmail-core/internal/service/okwhip/sourcingschema"
	"billionmail-core/internal/service/okwhip/suppression"
	"net"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

func bounded(value string, min, max int) bool {
	if !utf8.ValidString(value) {
		return false
	}
	size := utf8.RuneCountInString(value)
	return size >= min && size <= max && !strings.ContainsRune(value, 0)
}

func oneOf(value string, values ...string) bool {
	for _, candidate := range values {
		if value == candidate {
			return true
		}
	}
	return false
}

func stringList(values []string) bool {
	if len(values) > 20 {
		return false
	}
	for _, value := range values {
		if !bounded(value, 1, 100) || strings.TrimSpace(value) != value {
			return false
		}
	}
	return true
}

func date(value string) bool {
	if value == "" {
		return true
	}
	_, err := time.Parse("2006-01-02", value)
	return err == nil
}

func validTime(value int64) bool { return value > 0 && value <= time.Now().Add(5*time.Minute).Unix() }

func publicDomain(value string) (string, error) {
	key, err := suppression.Normalize("domain", value)
	if err != nil || !strings.Contains(key, ".") || net.ParseIP(key) != nil || strings.HasSuffix(key, ".localhost") || strings.HasSuffix(key, ".local") || strings.HasSuffix(key, ".internal") {
		return "", invalid("invalid public company domain")
	}
	return key, nil
}

func sourceURL(value string) bool {
	if !bounded(value, 1, 2048) || strings.TrimSpace(value) != value || strings.ContainsAny(value, "\\\r\n\t") {
		return false
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Fragment != "" || parsed.Opaque != "" || parsed.Port() != "" && parsed.Port() != "443" {
		return false
	}
	_, err = publicDomain(parsed.Hostname())
	return err == nil
}

func normalizedName(value string) string {
	return strings.ToLower(strings.Join(strings.FieldsFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) }), " "))
}

func ValidateConfigInput(name string, config StrategyConfig) error {
	if !bounded(strings.TrimSpace(name), 1, 100) || strings.TrimSpace(name) != name || config.GroupID <= 0 || config.ReviewMode != "owner" || config.MaxCompanies < 1 || config.MaxCompanies > 1000 || config.MaxQueries < 1 || config.MaxQueries > 100 || config.MaxPages < 1 || config.MaxPages > 100 || config.MaxModelCalls < 0 || config.MaxModelCalls > 100 || config.MaxTokens < 0 || config.MaxTokens > 1000000 {
		return invalid("invalid strategy name, group or budget")
	}
	for _, list := range [][]string{config.Products, config.BuyerRoles, config.Exclusions, config.AllowedSources, config.RequiredFields} {
		if !stringList(list) {
			return invalid("invalid strategy list")
		}
	}
	for _, source := range config.AllowedSources {
		if !oneOf(source, "customs", "open_data", "trade_show", "directory", "vendor", "manual", "web") {
			return invalid("invalid allowed source")
		}
	}
	return ValidateFilters(config.Filters)
}

func ValidateFilters(filters Filters) error {
	if sourcingschema.ValidateFilters(filters) != nil {
		return invalid("invalid shared filter schema")
	}
	if (filters.SchemaVersion != 1 && filters.SchemaVersion != 2) || !oneOf(filters.Website, "any", "required", "missing") || !oneOf(filters.PublicEmail, "any", "required", "missing") || filters.MinEvidenceCompleteness < 0 || filters.MinEvidenceCompleteness > 100 || filters.Purchase.MinShipments < 0 || filters.Purchase.MinShipments > 1000000000 || !date(filters.Purchase.From) || !date(filters.Purchase.To) || filters.Purchase.From != "" && filters.Purchase.To != "" && filters.Purchase.From > filters.Purchase.To {
		return invalid("invalid filter schema or parameters")
	}
	for _, keywords := range [][]Keyword{filters.IncludeAll, filters.IncludeAny, filters.Exclude} {
		if len(keywords) > 20 {
			return invalid("at most twenty keywords per list")
		}
		for _, keyword := range keywords {
			if !bounded(keyword.Term, 1, 100) || strings.TrimSpace(keyword.Term) != keyword.Term || !oneOf(keyword.Match, "exact", "fuzzy") {
				return invalid("invalid keyword")
			}
		}
	}
	for _, list := range [][]string{filters.Countries, filters.States, filters.CompanyTypes, filters.CompanyTypeLabels, filters.Industries, filters.SizeBands, filters.Purchase.Products, filters.Purchase.HSCodes} {
		if !stringList(list) {
			return invalid("invalid filter list")
		}
	}
	for _, companyType := range filters.CompanyTypes {
		if !validCompanyType(companyType) || companyType == "unknown" {
			return invalid("invalid filter company type")
		}
	}
	return nil
}

func validCompanyType(value string) bool {
	return oneOf(value, "importer", "distributor_wholesale", "foodservice_supplier", "bakery", "cafe", "restaurant_group", "dairy_dessert", "other_food", "unknown")
}

func validateCompany(input CompanyInput) (CompanyInput, error) {
	input.Name = strings.TrimSpace(input.Name)
	if input.EntityRole == "" {
		input.EntityRole = "unknown"
	}
	if input.CompanyType == "" {
		input.CompanyType = "unknown"
	}
	input.CompanyTypeLabel = strings.TrimSpace(input.CompanyTypeLabel)
	if !bounded(input.CompanyTypeLabel, 0, 100) {
		return input, invalid("invalid custom company type")
	}
	if !bounded(input.Name, 1, 200) || normalizedName(input.Name) == "" || !bounded(input.Country, 0, 100) || !bounded(input.State, 0, 100) || !bounded(input.Industry, 0, 100) || !bounded(input.SizeBand, 0, 100) || !bounded(input.Notes, 0, 2000) || !oneOf(input.EntityRole, "buyer", "forwarder", "broker", "unknown") || !validCompanyType(input.CompanyType) || !stringList(input.Products) || !stringList(input.HSCodes) || !date(input.ShipmentDate) || input.ShipmentCount < 0 || input.ShipmentCount > 1000000000 {
		return input, invalid("invalid company fields")
	}
	if input.Domain != "" {
		key, err := publicDomain(strings.TrimSpace(input.Domain))
		if err != nil {
			return input, err
		}
		input.Domain = key
	}
	return input, nil
}

func validateContact(input ContactInput) (ContactInput, error) {
	key, err := suppression.Normalize("email", input.Email)
	if err != nil || !bounded(input.Name, 0, 200) || !bounded(input.Role, 0, 100) || !oneOf(input.EmailSourceKind, "company_site", "official_listing", "owner_entered", "vendor") || !oneOf(input.VerificationStatus, "none", "valid", "accept_all", "unknown", "invalid") || !bounded(input.Checker, 0, 100) {
		return input, invalid("invalid sourced contact")
	}
	input.Email = key
	if input.EmailSourceURL != "" && !sourceURL(input.EmailSourceURL) {
		return input, invalid("invalid email source URL")
	}
	if input.VerificationStatus == "valid" && (input.EmailSourceURL == "" || strings.TrimSpace(input.Checker) == "" || !validTime(input.CheckedAt)) {
		return input, invalid("valid contact requires source and verification details")
	}
	if input.CheckedAt != 0 && !validTime(input.CheckedAt) {
		return input, invalid("invalid verification time")
	}
	return input, nil
}

func validateEvidence(input EvidenceInput) error {
	if !bounded(input.Field, 1, 100) || !bounded(input.Value, 0, 2000) || !bounded(input.Excerpt, 0, 1000) || !oneOf(input.Kind, "customs_shipment", "web_page", "listing", "open_data_row", "owner_note") || !oneOf(input.Label, "fact", "inference", "unknown") || !validTime(input.RetrievedAt) || len(input.BasisEvidenceIDs) > 20 || input.ImportBatchID < 0 || input.ImportRow < 0 {
		return invalid("invalid evidence fields")
	}
	if input.SourceURL != "" && !sourceURL(input.SourceURL) {
		return invalid("invalid evidence URL")
	}
	if input.Label == "fact" && input.SourceURL == "" && (input.ImportBatchID <= 0 || input.ImportRow < 2) {
		return invalid("fact requires a source")
	}
	if input.Label == "inference" && len(input.BasisEvidenceIDs) == 0 {
		return invalid("inference requires evidence")
	}
	return nil
}
