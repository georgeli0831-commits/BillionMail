package sourcingai

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"fmt"
	"strings"
	"testing"
)

func filterFixture() (sourcing.CompanyDetail, job) {
	detail := sourcing.CompanyDetail{Company: sourcing.Company{ID: 1, Version: 1, CompanyInput: sourcing.CompanyInput{Name: "Synthetic Bakery", Country: "CA", CompanyType: "bakery", EntityRole: "buyer"}}, Evidence: []sourcing.Evidence{{ID: 1, EvidenceInput: sourcing.EvidenceInput{Field: "company_type", Value: "bakery", Label: "fact", SourceURL: "https://example.com/about", RetrievedAt: 100}}}}
	return detail, job{Input: StartInput{Filters: sourcing.Filters{SchemaVersion: 1, Website: "any", PublicEmail: "any"}}}
}

func TestAIFiltersReuseStrictRulesSeparateFromScores(t *testing.T) {
	detail, j := filterFixture()
	j.Input.Filters.IncludeAll = []sourcing.Keyword{{Term: "bakery", Match: "exact"}}
	j.Input.Filters.Countries = []string{"US"}
	var result CompanyResult
	stop, err := updateEvaluation(detail, j, &result)
	if err != nil || !stop || result.Status != "filtered_out" || result.FilterResult.Classification != "failed" || result.Screening.FoodFit.Value == nil {
		t.Fatal("known mismatch did not stop independently of fit score")
	}
	detail.Company.Country = ""
	stop, err = updateEvaluation(detail, j, &result)
	if err != nil || stop || result.FilterResult.Classification != "unknown" {
		t.Fatal("unknown field was treated as known mismatch")
	}
	j.Input.Filters.Countries = []string{}
	j.Input.Filters.Exclude = []sourcing.Keyword{{Term: "bakery", Match: "exact"}}
	stop, err = updateEvaluation(detail, j, &result)
	if err != nil || !stop || result.Status != "excluded" || result.FilterResult.Classification != "excluded" {
		t.Fatal("shared exclusion keyword ignored")
	}
}

func TestAIFiltersDoNotPromoteInferenceToRecordedField(t *testing.T) {
	detail, j := filterFixture()
	detail.Company.CompanyType = "unknown"
	detail.Evidence[0].Label = "inference"
	detail.Evidence[0].BasisEvidenceIDs = []int64{2}
	j.Input.Filters.CompanyTypes = []string{"bakery"}
	var result CompanyResult
	stop, err := updateEvaluation(detail, j, &result)
	if err != nil || stop || result.FilterResult.Classification != "unknown" || detail.Company.CompanyType != "unknown" {
		t.Fatal("AI inference silently became a recorded company type")
	}
	if result.Screening.FoodFit.Value == nil {
		t.Fatal("separate provisional inference score lost")
	}
}

func TestAIFiltersKeepUnsupportedSourceParametersVisible(t *testing.T) {
	detail, j := filterFixture()
	j.Input.Filters.Purchase = sourcing.PurchaseFilters{From: "2026-01-01", MinShipments: 5}
	var result CompanyResult
	_, err := updateEvaluation(detail, j, &result)
	if err != nil || !includes(result.FilterResult.Unsupported, "purchase.min_shipments_in_window") {
		t.Fatal("unsupported purchase window silently applied", result.FilterResult.Unsupported)
	}
	found := false
	for _, condition := range result.FilterResult.Conditions {
		if condition.Field == "purchase.min_shipments_in_window" && condition.Status == "unsupported" {
			found = true
		}
	}
	if !found {
		t.Fatal("unsupported per-company condition missing")
	}
}

func TestLargeAIResultsCompactDetailsWithoutDroppingFilterDecisions(t *testing.T) {
	result := CompanyResult{Status: "success", FilterResult: FilterResult{Classification: "matched", Conditions: []sourcingsearch.Condition{}}}
	source := "https://example.com/?q=" + strings.Repeat("&", 2000)
	for index := 0; index < 60; index++ {
		result.FilterResult.Conditions = append(result.FilterResult.Conditions, sourcingsearch.Condition{Field: fmt.Sprintf("include_all[%d]", index), Status: "matched", Term: strings.Repeat("<", 100), Actual: strings.Repeat("<", 80), EvidenceStatus: "cited", Evidence: []sourcingsearch.Citation{{ID: int64(index + 1), SourceURL: source, RetrievedAt: 100}}})
	}
	for _, field := range []string{"company_type", "entity_role", "industry", "products", "email", "food_fit_reason", "purchase_signal_reason"} {
		result.Findings = append(result.Findings, Finding{Field: field, Value: strings.Repeat("<", 1000), Quote: strings.Repeat("<", 1000), SourceURL: source, EvidenceID: 1})
	}
	if len(encode(result)) <= 256<<10 {
		t.Fatal("boundary fixture was not oversized")
	}
	compact := compactResult(result)
	if len(encode(compact)) > 256<<10 || !compact.DetailsTruncated || compact.FilterResult.Classification != "matched" || len(compact.FilterResult.Conditions) != 60 {
		t.Fatal("bounded result lost classifications or exceeded response bound")
	}
	for index, condition := range compact.FilterResult.Conditions {
		if condition.Status != "matched" || condition.Evidence[0].ID != int64(index+1) {
			t.Fatal("filter decision or citation identity changed")
		}
	}
	if result.FilterResult.Conditions[0].Evidence[0].SourceURL == "" {
		t.Fatal("compaction mutated original source details")
	}
}
