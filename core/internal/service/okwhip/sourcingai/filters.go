package sourcingai

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"context"
	"encoding/json"
)

func unknownFilters() FilterResult {
	return FilterResult{Classification: "unknown", Conditions: []sourcingsearch.Condition{}, Applied: []string{}, Unsupported: []string{}}
}

// updateEvaluation shares all keyword/parameter semantics with local search.
// It does not promote inference to a company record or combine fit scores with
// the strict filter decision. Unknown remains eligible for bounded research.
func updateEvaluation(detail sourcing.CompanyDetail, j job, result *CompanyResult) (bool, error) {
	result.Screening = Screen(detail, j.Strategy)
	evaluate := sourcingsearch.EvaluateCompany
	if j.Input.TargetChannel == targetWhatsApp {
		evaluate = sourcingsearch.EvaluateWhatsAppCompany
	}
	hit, applied, unsupported, err := evaluate(detail, j.Input.Filters, j.Strategy.Config.RequiredFields)
	if err != nil {
		return false, err
	}
	result.FilterResult = FilterResult{Classification: hit.Classification, Conditions: hit.Conditions, Applied: applied, Unsupported: unsupported, CorpusTruncated: hit.CorpusTruncated, EvidenceCompleteness: hit.EvidenceCompleteness}
	if hit.Classification == "excluded" || result.Screening.Excluded {
		result.Status = "excluded"
		return true, nil
	}
	if hit.Classification == "failed" {
		result.Status = "filtered_out"
		return true, nil
	}
	return false, nil
}

func (s *Store) refreshEvaluation(ctx context.Context, j job, detail sourcing.CompanyDetail, result *CompanyResult) (sourcing.CompanyDetail, bool, error) {
	latest, err := sourcing.NewStore(s.DB).GetCompany(ctx, detail.Company.ID)
	if err != nil {
		return detail, false, err
	}
	if latest.Company.Version != detail.Company.Version {
		return detail, false, sourcing.ErrConflict
	}
	stop, err := updateEvaluation(latest, j, result)
	return latest, stop, err
}

// Detailed source material is still in the company service. This uncommon
// summary fallback preserves every strict condition/status and citation ID,
// while keeping the existing per-company/transport response bound honest.
func compactResult(value CompanyResult) CompanyResult {
	if len(encode(value)) <= 256<<10 {
		return value
	}
	raw, _ := json.Marshal(value)
	var result CompanyResult
	if json.Unmarshal(raw, &result) != nil {
		return value
	}
	result.DetailsTruncated = true
	for index := range result.Findings {
		finding := &result.Findings[index]
		finding.Quote = cutBytes(finding.Quote, 300)
		finding.Value = cutBytes(finding.Value, 300)
		finding.SourceURL = ""
	}
	for index := range result.FilterResult.Conditions {
		for citation := range result.FilterResult.Conditions[index].Evidence {
			result.FilterResult.Conditions[index].Evidence[citation].SourceURL = ""
		}
	}
	return result
}
