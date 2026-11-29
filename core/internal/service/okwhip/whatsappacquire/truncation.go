package whatsappacquire

import (
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"strings"
)

// Keyword absence and evidence-completeness scores depend on unseen evidence.
// Recorded strict parameters retain their original result even when evidence
// was truncated. This adjusts completeness, never reimplements matching rules.
func incompleteEvidence(hit sourcingsearch.Hit) sourcingsearch.Hit {
	if hit.Classification == "excluded" {
		return hit
	}
	knownFailure := false
	for index, item := range hit.Conditions {
		if item.Status != "failed" {
			continue
		}
		if strings.HasPrefix(item.Field, "include_all[") || strings.HasPrefix(item.Field, "include_any[") || item.Field == "min_evidence_completeness" {
			hit.Conditions[index].Status = "unknown"
			hit.Conditions[index].Reason = "证据达到读取上限，未读取内容可能影响该条件，需核实"
		} else {
			knownFailure = true
		}
	}
	if hit.Classification == "failed" && !knownFailure {
		hit.Classification = "unknown"
	}
	hit.CorpusTruncated = true
	return hit
}
