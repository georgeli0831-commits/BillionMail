package sourcing

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"

	"github.com/gogf/gf/v2/database/gdb"
)

var negatedMisuse = regexp.MustCompile(`(?:^| )(?:not|not for|not intended for|no|never|do not|must not) $`)

func positivePhrase(value, phrase string) bool {
	for start := 0; start < len(value); {
		index := strings.Index(value[start:], phrase)
		if index < 0 {
			return false
		}
		index += start
		end := index + len(phrase)
		if phrase[0] < 128 && (index > 0 && value[index-1] != ' ' || end < len(value) && value[end] != ' ') {
			start = end
			continue
		}
		prefix := value[:index]
		if len(prefix) > 40 {
			prefix = prefix[len(prefix)-40:]
		}
		negated := negatedMisuse.MatchString(prefix)
		for _, marker := range []string{"非", "不是", "禁止", "不得", "不用于", "不供"} {
			negated = negated || strings.HasSuffix(strings.TrimSpace(prefix), marker)
		}
		if !negated {
			return true
		}
		start = index + len(phrase)
	}
	return false
}

// HasExplicitMisuseEvidence shares the same conservative factual gate with
// search/screening. An inference or an ambiguous phrase cannot hard-exclude.
func HasExplicitMisuseEvidence(evidence []Evidence) bool {
	for _, entry := range evidence {
		if explicitMisuseFact(entry.EvidenceInput) {
			return true
		}
	}
	return false
}

// Only explicit company/product facts trigger this gate. Arbitrary page
// excerpts may contain safety warnings, and an ambiguous "party catering"
// phrase is never an abuse classification.
func explicitMisuseFact(input EvidenceInput) bool {
	if input.Label != "fact" || !oneOf(input.Field, "name", "industry", "company_type", "business_type", "products", "product", "category", "exclusion_category") {
		return false
	}
	value := strings.ToLower(strings.Join(strings.FieldsFunc(input.Value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) }), " "))
	if oneOf(value, "tobacco", "vape", "smoke shop", "head shop", "recreational n2o", "recreational nitrous oxide") {
		return true
	}
	for _, phrase := range []string{"tobacco shop", "tobacco store", "vape shop", "vape store", "smoke shop", "smoke store", "head shop", "headshop", "recreational n2o", "recreational nitrous", "n2o for inhalation", "nitrous oxide for inhalation", "get high", "party supplies", "电子烟店", "烟草店", "烟店", "娱乐用氧化亚氮", "笑气吸入"} {
		if positivePhrase(value, phrase) {
			return true
		}
	}
	return false
}

func clearExclusionsTx(tx gdb.TX, companyID int64) error {
	rows, err := tx.GetAll(`SELECT data FROM okwhip_sourcing_evidence WHERE company_id=?`, companyID)
	if err != nil {
		return err
	}
	for _, row := range rows {
		var evidence EvidenceInput
		if err := json.Unmarshal(row["data"].Bytes(), &evidence); err != nil {
			return err
		}
		if explicitMisuseFact(evidence) {
			return ErrApproval
		}
	}
	return nil
}
