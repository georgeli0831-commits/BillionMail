package sourcingai

import (
	"billionmail-core/internal/service/okwhip/sourcingweb"
	"testing"
	"time"
)

func TestPartialFieldContractsCannotBeMaskedBySourceQuoteOrFactErrors(t *testing.T) {
	page := sourcingweb.Page{SourceURL: "https://example.com/", Text: "We sell whipped cream.", RetrievedAt: time.Now().Unix()}
	good := modelFinding{Field: "products", Value: "whipped cream", Label: "fact", Quote: page.Text, SourceURL: page.SourceURL}
	for _, item := range []struct {
		name              string
		bad               modelFinding
		global, strictOld OutputErrorReason
	}{
		{"company-type-and-source", modelFinding{Field: "company_type", Value: "invented_type", Label: "inference", Quote: page.Text, SourceURL: "https://not-seen.invalid/"}, OutputCompanyType, OutputSource},
		{"role-and-quote", modelFinding{Field: "entity_role", Value: "owneradmin", Label: "inference", Quote: "fabricated", SourceURL: page.SourceURL}, OutputEntityRole, OutputQuoteNotVerbatim},
		{"email-label-and-source", modelFinding{Field: "email", Value: "fake@not-seen.invalid", Label: "inference", Quote: page.Text, SourceURL: "https://not-seen.invalid/"}, OutputEmailLabel, OutputSource},
		{"classification-label-and-fact", modelFinding{Field: "company_type", Value: "bakery", Label: "fact", Quote: page.Text, SourceURL: page.SourceURL}, OutputInferenceLabel, OutputFactNotVerbatim},
		{"food-fit-label-and-source", modelFinding{Field: "food_fit_reason", Value: "food match", Label: "fact", Quote: page.Text, SourceURL: "https://not-seen.invalid/"}, OutputInferenceLabel, OutputSource},
		{"purchase-label-and-quote", modelFinding{Field: "purchase_signal_reason", Value: "purchase match", Label: "fact", Quote: "fabricated", SourceURL: page.SourceURL}, OutputInferenceLabel, OutputQuoteNotVerbatim},
	} {
		t.Run(item.name, func(t *testing.T) {
			for _, findings := range [][]modelFinding{{good, item.bad}, {item.bad, good}} {
				result, err := validateOutputDetailedForTarget(outputJSON(findings...), []sourcingweb.Page{page}, "", "example.com")
				assertOutputReason(t, err, item.global)
				if len(result.Findings) != 0 || len(result.Warnings) != 0 {
					t.Fatal("field contract was converted into a partial finding or warning")
				}
			}
			_, err := validateOutput(outputJSON(item.bad), []sourcingweb.Page{page})
			assertOutputReason(t, err, item.strictOld)
		})
	}
}

func TestPartialPreflightStillCanonicalizesUnknownAndKeepsOnlyThreeSeparableReasons(t *testing.T) {
	page := sourcingweb.Page{SourceURL: "https://example.com/", Text: "We sell whipped cream.", RetrievedAt: time.Now().Unix()}
	good := modelFinding{Field: "products", Value: "whipped cream", Label: "fact", Quote: page.Text, SourceURL: page.SourceURL}
	unknown := modelFinding{Field: "company_type", Value: "unsubstantiated", Label: "unknown", Quote: "untrusted", SourceURL: "https://not-seen.invalid/"}
	result, err := validateOutputDetailedForTarget(outputJSON(good, unknown), []sourcingweb.Page{page}, "", "example.com")
	if err != nil || len(result.Findings) != 2 || len(result.Warnings) != 0 {
		t.Fatal("global field preflight changed safe unknown canonicalization")
	}
	assertEmptyUnknown(t, result.Findings[1])
	for _, reason := range []OutputErrorReason{OutputCompanyType, OutputEntityRole, OutputInferenceLabel, OutputEmailLabel, OutputContactLabel} {
		if separableOutputError(reason) {
			t.Fatal("global field contract was added to the separable allowlist")
		}
	}
}
