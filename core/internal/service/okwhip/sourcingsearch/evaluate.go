package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"fmt"
	"strings"
)

func condition(field, term, status, actual, reason string, citation *Citation) Condition {
	result := Condition{Field: field, Term: clip(term, 100), Status: status, Actual: clip(actual, 80), Reason: reason, EvidenceStatus: "uncited", Evidence: []Citation{}}
	if actual == "" {
		result.EvidenceStatus = "unknown"
	}
	if citation != nil {
		result.EvidenceStatus = "cited"
		result.Evidence = append(result.Evidence, *citation)
	}
	return result
}

func keywordCondition(field string, keyword sourcing.Keyword, text corpus) Condition {
	for _, part := range text.fields {
		matched := exactPhrase(part.value, keyword.Term)
		if keyword.Match == "fuzzy" {
			matched = matched || fuzzyPhrase(part.words, keyword.Term)
		}
		if matched {
			result := condition(field, keyword.Term, "matched", part.value, "关键词与已记录字段匹配", part.citation)
			result.SourceField = part.field
			return result
		}
	}
	if text.truncated {
		return condition(field, keyword.Term, "unknown", "", "检索文本达到上限，剩余内容未检索", nil)
	}
	return condition(field, keyword.Term, "failed", "", "已记录字段中没有该关键词", nil)
}

func evaluate(r record, filters sourcing.Filters, requiredFields []string) Hit {
	return evaluateWithEmailPolicy(r, filters, requiredFields, true)
}

func evaluateWithEmailPolicy(r record, filters sourcing.Filters, requiredFields []string, emailPolicy bool) Hit {
	company := r.company
	hit := Hit{CompanyID: company.ID, CompanyVersion: company.Version, Name: company.Name, Domain: company.Domain, Country: company.Country, State: company.State, EntityRole: company.EntityRole, CompanyType: company.CompanyType, CompanyTypeLabel: company.CompanyTypeLabel, CompanyStatus: company.Status, DomainSuppressed: company.DomainSuppressed, Classification: "matched", Conditions: []Condition{}}
	blockedContacts := 0
	for _, contact := range r.contacts {
		hit.ContactSuppressed = hit.ContactSuppressed || contact.Suppressed
		if contact.Suppressed {
			blockedContacts++
		}
	}
	if company.Status == "excluded" || company.DomainSuppressed || company.EntityRole == "forwarder" || company.EntityRole == "broker" || emailPolicy && len(r.contacts) > 0 && blockedContacts == len(r.contacts) || sourcing.HasExplicitMisuseEvidence(r.evidence) {
		hit.Classification = "excluded"
		hit.Conditions = append(hit.Conditions, condition("policy", "", "failed", company.EntityRole, "禁止联系、已排除、非买方身份或明确滥用证据优先阻止进入结果", nil))
		return hit
	}
	unknown, failed := false, false
	add := func(item Condition) {
		hit.Conditions = append(hit.Conditions, item)
		unknown = unknown || item.Status == "unknown"
		failed = failed || item.Status == "failed"
	}
	if company.EntityRole == "unknown" || company.EntityRole == "" {
		add(condition("entity_role", "buyer", "unknown", "", "买方身份尚未确认，需审核", nil))
	}
	if emailPolicy && blockedContacts > 0 {
		add(condition("contacts.suppression", "", "unknown", "", "部分已记录邮箱禁止联系，须人工选择可联系地址", nil))
	}
	text := r.text()
	hit.CorpusTruncated = text.truncated
	for index, keyword := range filters.Exclude {
		item := keywordCondition(fmt.Sprintf("exclude[%d]", index), keyword, text)
		if item.Status == "matched" {
			item.Status, item.Reason = "failed", "已记录字段命中排除关键词"
			hit.Conditions = append(hit.Conditions, item)
			hit.Classification = "excluded"
			return hit
		}
		if item.Status == "failed" {
			item.Status, item.Reason = "matched", "已记录字段未命中排除关键词"
		}
		add(item)
	}
	for index, keyword := range filters.IncludeAll {
		add(keywordCondition(fmt.Sprintf("include_all[%d]", index), keyword, text))
	}
	anyMatched, anyUnknown := false, false
	for index, keyword := range filters.IncludeAny {
		item := keywordCondition(fmt.Sprintf("include_any[%d]", index), keyword, text)
		hit.Conditions = append(hit.Conditions, item)
		anyMatched = anyMatched || item.Status == "matched"
		anyUnknown = anyUnknown || item.Status == "unknown"
	}
	if len(filters.IncludeAny) > 0 && !anyMatched {
		if anyUnknown {
			unknown = true
		} else {
			failed = true
		}
	}
	for _, input := range []struct {
		field  string
		values []string
	}{{"country", filters.Countries}, {"state", filters.States}, {"industry", filters.Industries}, {"size_band", filters.SizeBands}} {
		if len(input.values) > 0 {
			add(recordFilter(r, input.field, input.values))
		}
	}
	if item := companyTypeCondition(r, filters); item != nil {
		add(*item)
	}
	for _, item := range availabilityConditions(r, filters) {
		add(item)
	}
	for _, item := range purchaseConditions(r, filters.Purchase) {
		add(item)
	}
	hit.EvidenceCompleteness = evidenceCompleteness(r, requiredFields)
	if filters.MinEvidenceCompleteness > 0 {
		status := "failed"
		if hit.EvidenceCompleteness >= filters.MinEvidenceCompleteness {
			status = "matched"
		}
		add(condition("min_evidence_completeness", fmt.Sprint(filters.MinEvidenceCompleteness), status, fmt.Sprint(hit.EvidenceCompleteness), "按策略所需字段中已有引用事实的比例计算；引用不等于独立核验", nil))
	}
	if failed {
		hit.Classification = "failed"
	} else if unknown {
		hit.Classification = "unknown"
	}
	return hit
}

func recordFilter(r record, field string, requested []string) Condition {
	value := valueOf(r.company, field)
	if value == "" {
		return condition(field, strings.Join(requested, " | "), "unknown", "", "尚未记录该字段，未据此认定不符合", nil)
	}
	status := "failed"
	for _, candidate := range requested {
		if strings.EqualFold(value, candidate) || field == "company_type_label" && sourcing.TaxonomyKey(value) == sourcing.TaxonomyKey(candidate) {
			status = "matched"
		}
	}
	return condition(field, strings.Join(requested, " | "), status, value, "比较已记录字段；未引用字段不宣称已核验", r.citation(field, value))
}
