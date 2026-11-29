package sourcing

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestExplicitMisuseOnly(t *testing.T) {
	for _, value := range []string{"party catering", "high quality foodservice", "foodservice safety: do not inhale", "coffee catering", "culinary N2O, not for recreational N2O", "no tobacco shop", "不用于娱乐用氧化亚氮"} {
		if explicitMisuseFact(EvidenceInput{Field: "industry", Value: value, Label: "fact"}) {
			t.Fatalf("ambiguous or culinary fact excluded: %s", value)
		}
	}
	if !explicitMisuseFact(EvidenceInput{Field: "products", Value: "recreational N2O", Label: "fact"}) || explicitMisuseFact(EvidenceInput{Field: "products", Value: "recreational N2O", Label: "inference"}) {
		t.Fatal("facts/inferences were conflated")
	}
}

func TestPostgresExclusionsBeatOwnerApproval(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	strategy := createStrategy(t, s, "strategy-exclusion")
	for index, value := range []string{"party catering", "recreational N2O"} {
		company := createCandidate(t, s, strategy, "Synthetic exclusion", "candidate-exclusion-"+value)
		company = contactCandidate(t, s, company, "public@synthetic.example.invalid", "contact-exclusion-"+value)
		evidence := EvidenceInput{Field: "products", Value: value, Kind: "web_page", SourceURL: "https://synthetic.example.invalid/products", RetrievedAt: time.Now().Unix(), Excerpt: value, Label: "fact"}
		company, err := s.AddEvidence(ctx, company.Company.ID, company.Company.Version, evidence, testActor("evidence-exclusion-"+value))
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.Approve(ctx, company.Company.ID, company.Company.Version, company.Contacts[0].ID, true, testActor("approval-exclusion-"+value))
		if index == 0 && err != nil || index == 1 && !errors.Is(err, ErrApproval) {
			t.Fatalf("exclusion result for %s: %v", value, err)
		}
	}
	if count(t, s.DB, "okwhip_sourcing_prospects") != 1 {
		t.Fatal("clear exclusions failed")
	}
}
