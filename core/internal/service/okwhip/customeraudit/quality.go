package customeraudit

import (
	"encoding/json"
	"regexp"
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
		issues = append(issues, businessIssues(row)...)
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
func (s *Store) recordQuality(tx gdb.TX, run *Run, e entity, issues []string) error {
	if len(issues) == 0 {
		return nil
	}
	members := []Member{{ID: e.ID, Fingerprint: e.Fingerprint, Summary: e.Summary}}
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

// businessIssues reviews a company's business classification: company type
// (unknown is unclassified), industry and products are recorded, each recorded
// value is backed by a sourced fact (label fact, retrieved, with a URL, an
// import row or an immutable multi-source link), and the record matches its
// own strategy version's D4 recorded-field conditions with the search's
// comparison. Nothing is inferred or filled in: a missing value stays
// unknown and is listed for manual review.
func businessIssues(row gdb.Record) []string {
	var data sourcing.CompanyInput
	_ = json.Unmarshal(row["data"].Bytes(), &data)
	facts := map[string]bool{}
	for _, field := range strings.Split(str(row, "fact_fields"), ",") {
		facts[strings.TrimSpace(field)] = true
	}
	sourced := func(fields []string) bool {
		for _, field := range fields {
			if facts[field] {
				return true
			}
		}
		return false
	}
	products := 0
	for _, product := range data.Products {
		if strings.TrimSpace(product) != "" {
			products++
		}
	}
	typed := (data.CompanyType != "" && data.CompanyType != "unknown") || strings.TrimSpace(data.CompanyTypeLabel) != ""
	industry := strings.TrimSpace(data.Industry) != ""
	issues := []string{}
	add := func(ok bool, reason string) {
		if !ok {
			issues = append(issues, reason)
		}
	}
	add(typed, "unclassified_company_type")
	add(industry, "missing_industry")
	add(products > 0, "missing_products")
	add(!typed || sourced(typeFields), "unsourced_company_type")
	add(!industry || sourced(industryFields), "unsourced_industry")
	add(products == 0 || sourced(productFields), "unsourced_products")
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
	return issues
}
