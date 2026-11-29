package sourcing

import "testing"

func TestExclusionPhraseHasWordBoundaries(t *testing.T) {
	for _, value := range []string{"budget high quality bakery products", "ahead shopping centre", "party catering", "not for recreational N2O"} {
		if HasExplicitMisuseEvidence([]Evidence{{EvidenceInput: EvidenceInput{Field: "products", Value: value, Label: "fact"}}}) {
			t.Fatalf("ambiguous or negated value hard excluded: %s", value)
		}
	}
	if !HasExplicitMisuseEvidence([]Evidence{{EvidenceInput: EvidenceInput{Field: "products", Value: "Recreational N2O products", Label: "fact"}}}) {
		t.Fatal("explicit sourced misuse not blocked")
	}
}
