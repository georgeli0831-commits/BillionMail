package customeraudit

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"

	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingsearch"

	"github.com/gogf/gf/v2/database/gdb"
)

// Data quality checks run on every scanned record, not only on duplicate
// pairs. Each record with issues becomes one 'quality' finding. Quality
// findings are for review only: they are never archived automatically, and
// nothing here edits a record.

var (
	emailPattern  = regexp.MustCompile(`^[A-Za-z0-9.!#$%&'*+/=?^_{|}~-]+@[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?)*\.[A-Za-z]{2,}$`)
	domainPattern = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}$`)
	phonePattern  = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)
)

// QualityReasons are the closed set of quality issue codes.
var QualityReasons = []string{
	"missing_name", "missing_website", "invalid_domain", "missing_country", "missing_state",
	"no_evidence", "evidence_without_source", "excluded_without_reason", "contact_domain_mismatch",
	"invalid_email", "missing_email_source", "verification_invalid", "email_domain_mismatch",
	"missing_company", "missing_group", "invalid_phone", "blocked_without_reason",
	// Business classification: basic format checks are not business quality.
	"unclassified_company_type", "missing_industry", "missing_products",
	"unsourced_company_type", "unsourced_industry", "unsourced_products",
	"conflicting_company_type", "conflicting_industry", "conflicting_products",
	"strategy_mismatch", "strategy_unverified",
}

func validEmail(email string) bool {
	email = strings.TrimSpace(email)
	return len(email) <= 254 && emailPattern.MatchString(email)
}

func emailDomain(email string) string {
	at := strings.LastIndex(email, "@")
	if at < 0 {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(email[at+1:]))
}

// sameSite reports whether an email domain belongs to the company domain
// (equal, or a subdomain of it, either way round).
func sameSite(emailHost, companyDomain string) bool {
	companyDomain = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(companyDomain)), "www.")
	if emailHost == "" || companyDomain == "" {
		return true // nothing to compare; missing values are reported separately
	}
	return emailHost == companyDomain || strings.HasSuffix(emailHost, "."+companyDomain) || strings.HasSuffix(companyDomain, "."+emailHost)
}

func qualityIssues(kind string, row gdb.Record) []string {
	issues := []string{}
	add := func(ok bool, reason string) {
		if !ok {
			issues = append(issues, reason)
		}
	}
	companyLinked := func() {
		add(row["company_exists"].Int() > 0, "missing_company")
	}
	switch kind {
	case KindCompany:
		domain := strings.ToLower(strings.TrimSpace(str(row, "domain")))
		add(strings.TrimSpace(str(row, "name")) != "", "missing_name")
		add(domain != "", "missing_website")
		add(domain == "" || domainPattern.MatchString(strings.TrimPrefix(domain, "www.")), "invalid_domain")
		country := strings.ToUpper(strings.TrimSpace(str(row, "country")))
		add(country != "", "missing_country")
		add(country != "US" || strings.TrimSpace(str(row, "state")) != "", "missing_state")
		evidence := str(row, "related_evidence")
		add(evidence != "" && !strings.HasPrefix(evidence, "0:"), "no_evidence")
		add(row["evidence_without_source"].Int() == 0, "evidence_without_source")
		add(str(row, "status") != "excluded" || strings.TrimSpace(str(row, "exclusion_reason")) != "", "excluded_without_reason")
		mismatch := false
		for _, entry := range strings.Split(str(row, "related_contacts"), ",") {
			if email, _, ok := strings.Cut(entry, "="); ok && validEmail(email) && !sameSite(emailDomain(email), domain) {
				mismatch = true
			}
		}
		add(!mismatch, "contact_domain_mismatch")
		business, _ := businessIssues(row)
		issues = append(issues, business...)
	case KindCompanyContact:
		email := str(row, "email")
		var data struct {
			EmailSourceURL     string `json:"email_source_url"`
			VerificationStatus string `json:"verification_status"`
		}
		_ = json.Unmarshal(row["data"].Bytes(), &data)
		companyLinked()
		add(validEmail(email), "invalid_email")
		add(strings.TrimSpace(data.EmailSourceURL) != "", "missing_email_source")
		add(data.VerificationStatus != "invalid", "verification_invalid")
		add(!validEmail(email) || sameSite(emailDomain(email), str(row, "company_domain")), "email_domain_mismatch")
	case KindProspect:
		companyLinked()
		add(validEmail(str(row, "email")), "invalid_email")
		add(strings.TrimSpace(str(row, "email_source_url")) != "", "missing_email_source")
	case KindContact:
		add(validEmail(str(row, "email")), "invalid_email")
		add(row["group_id"].Int64() > 0, "missing_group")
	case KindWhatsApp:
		companyLinked()
		phone := strings.TrimSpace(str(row, "phone"))
		add(phone == "" || phonePattern.MatchString(phone), "invalid_phone")
		add(!row["blocked"].Bool() || strings.TrimSpace(str(row, "block_reason")) != "", "blocked_without_reason")
	}
	return issues
}

// recordQuality stores one quality finding for a record with issues.
func (s *Store) recordQuality(tx gdb.TX, run *Run, e entity, issues []string, row gdb.Record) error {
	if len(issues) == 0 {
		return nil
	}
	summary := e.Summary
	if e.Kind == KindCompany {
		if _, checks := businessIssues(row); len(checks) > 0 {
			summary = map[string]interface{}{}
			for k, v := range e.Summary {
				summary[k] = v
			}
			shown, truncated := shownEvidence(checks)
			summary["classification_evidence"] = shown
			summary["classification_evidence_total"] = len(checks)
			summary["classification_evidence_truncated"] = truncated
		}
	}
	members := []Member{{ID: e.ID, Fingerprint: e.Fingerprint, Summary: summary}}
	payload, _ := json.Marshal(map[string]interface{}{"sig": "quality:" + itoa(e.ID), "items": members})
	reasons, _ := json.Marshal(issues)
	now := s.now()
	result, err := tx.Exec(`INSERT INTO okwhip_customer_audit_findings(run_id,policy_version,kind,class,key_type,key_value,members,reasons,truncated,created_at,updated_at)
 VALUES(?,?,?,'quality','quality',?,?,?,FALSE,?,?) ON CONFLICT DO NOTHING`, run.ID, PolicyVersion, e.Kind, e.Kind+":"+itoa(e.ID), string(payload), string(reasons), now, now)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n > 0 {
		run.Quality++
	}
	return nil
}

// Evidence field names that support each business classification.
var (
	typeFields     = []string{"company_type", "company_type_label", "business_type"}
	industryFields = []string{"industry", "category"}
	productFields  = []string{"products", "product", "hs_codes"}
)

// EvidenceCheck is how one existing classification evidence row compares
// with the company's recorded value. It is shown on the finding so the
// reviewer sees the evidence id, value and fact/inference/unknown label.
// Verdict: match, conflict (a sourced fact says something else), other_product
// (a sourced product fact that is not among the recorded products),
// unrecorded (sourced, but the company has no value for that field) or
// unsourced (an inference, unknown, or a fact without a source).
type EvidenceCheck struct {
	ID      int64  `json:"id"`
	Field   string `json:"field"`
	Value   string `json:"value"`
	Label   string `json:"label"`
	Sourced bool   `json:"sourced"`
	Verdict string `json:"verdict"`
}

// maxShownEvidence bounds what a finding displays. Every evidence row is
// still evaluated; the display lists conflicts first, then the rest by id,
// and says when it was cut.
const maxShownEvidence = 100

func shownEvidence(checks []EvidenceCheck) ([]EvidenceCheck, bool) {
	rank := func(v string) int {
		switch v {
		case "conflict":
			return 0
		case "other_product":
			return 1
		}
		return 2
	}
	sorted := append([]EvidenceCheck{}, checks...)
	sort.SliceStable(sorted, func(i, j int) bool { return rank(sorted[i].Verdict) < rank(sorted[j].Verdict) })
	if len(sorted) > maxShownEvidence {
		return sorted[:maxShownEvidence], true
	}
	return sorted, false
}

func classKey(value string) string {
	return sourcing.TaxonomyKey(strings.ReplaceAll(value, "_", " "))
}

// businessIssues reviews a company's business classification: company type
// (unknown is unclassified), industry and products are recorded; each recorded
// value is backed by a sourced fact (label fact, retrieved, with a URL, an
// import row or an immutable multi-source link) whose value agrees with it; a
// sourced fact that contradicts the record is a conflict for manual review;
// and the record matches its own strategy version's D4 recorded-field
// conditions with the search's comparison. Nothing is inferred, overwritten
// or filled in; existing evidence is never changed.
func businessIssues(row gdb.Record) ([]string, []EvidenceCheck) {
	var data sourcing.CompanyInput
	_ = json.Unmarshal(row["data"].Bytes(), &data)
	var evidence []EvidenceCheck
	_ = json.Unmarshal(row["classification_evidence"].Bytes(), &evidence)
	in := func(field string, fields []string) bool {
		for _, f := range fields {
			if f == field {
				return true
			}
		}
		return false
	}
	products := []string{}
	for _, product := range data.Products {
		if key := classKey(product); key != "" {
			products = append(products, key)
		}
	}
	typeKeys := []string{}
	if data.CompanyType != "" && data.CompanyType != "unknown" {
		typeKeys = append(typeKeys, classKey(data.CompanyType))
	}
	if key := classKey(data.CompanyTypeLabel); key != "" {
		typeKeys = append(typeKeys, key)
	}
	industry := classKey(data.Industry)
	type dimension struct{ sourced, matched, conflicted bool }
	var typeDim, industryDim, productDim dimension
	namedProducts := false
	for i := range evidence {
		e := &evidence[i]
		value := classKey(e.Value)
		var dim *dimension
		recorded, matched := false, false
		switch {
		case in(e.Field, typeFields):
			dim, recorded = &typeDim, len(typeKeys) > 0
			for _, key := range typeKeys {
				matched = matched || key == value
			}
		case in(e.Field, industryFields):
			dim, recorded, matched = &industryDim, industry != "", industry == value
		case e.Field == "hs_codes":
			// An HS code backs the products dimension but is compared with
			// the recorded HS codes, never with product names.
			dim, recorded = &productDim, len(products) > 0
			code := digits(e.Value)
			for _, recordedCode := range data.HSCodes {
				rc := digits(recordedCode)
				matched = matched || code != "" && rc != "" && (strings.HasPrefix(rc, code) || strings.HasPrefix(code, rc))
			}
			if recorded && !matched && e.Sourced {
				e.Verdict = "other_product"
				dim.sourced = true
				continue
			}
		case in(e.Field, productFields):
			dim, recorded = &productDim, len(products) > 0
			for _, key := range products {
				matched = matched || value != "" && (strings.Contains(key, value) || strings.Contains(value, key))
			}
			if recorded && e.Sourced {
				namedProducts = true
			}
		default:
			continue
		}
		switch {
		case !e.Sourced:
			e.Verdict = "unsourced"
			continue
		case !recorded:
			e.Verdict = "unrecorded"
		case matched:
			e.Verdict = "match"
			dim.matched = true
		case dim == &productDim:
			e.Verdict = "other_product"
		default:
			e.Verdict = "conflict"
			dim.conflicted = true
		}
		dim.sourced = true
	}
	// Products are many-valued: a fact about another product is not by itself
	// a contradiction, but sourced product facts none of which match are.
	if namedProducts && !productDim.matched {
		productDim.conflicted = true
	}
	typed := len(typeKeys) > 0
	issues := []string{}
	add := func(ok bool, reason string) {
		if !ok {
			issues = append(issues, reason)
		}
	}
	add(typed, "unclassified_company_type")
	add(industry != "", "missing_industry")
	add(len(products) > 0, "missing_products")
	add(!typed || typeDim.sourced, "unsourced_company_type")
	add(industry == "" || industryDim.sourced, "unsourced_industry")
	add(len(products) == 0 || productDim.sourced, "unsourced_products")
	add(!typeDim.conflicted, "conflicting_company_type")
	add(!industryDim.conflicted, "conflicting_industry")
	add(!productDim.conflicted, "conflicting_products")
	if raw := row["strategy_filters"].Bytes(); len(raw) > 0 && string(raw) != "null" {
		var f sourcing.Filters
		if json.Unmarshal(raw, &f) == nil {
			recorded := sourcingsearch.RecordedFilters{Countries: f.Countries, States: f.States, CompanyTypes: f.CompanyTypes, CompanyTypeLabels: f.CompanyTypeLabels,
				Industries: f.Industries, SizeBands: f.SizeBands, Products: f.Purchase.Products, HSCodes: f.Purchase.HSCodes}
			if !recorded.Empty() {
				switch sourcingsearch.RecordedStatus(data, recorded) {
				case "failed":
					issues = append(issues, "strategy_mismatch")
				case "unknown":
					issues = append(issues, "strategy_unverified")
				}
			}
		}
	}
	return issues, evidence
}

func digits(value string) string {
	var b strings.Builder
	for _, r := range value {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
