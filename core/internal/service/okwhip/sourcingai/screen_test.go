package sourcingai

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"testing"
)

func TestScreenUnknownIsNotZeroAndIdentityComesFirst(t *testing.T) {
	detail := sourcing.CompanyDetail{Company: sourcing.Company{CompanyInput: sourcing.CompanyInput{EntityRole: "unknown"}}, Evidence: []sourcing.Evidence{}}
	result := Screen(detail, sourcing.Strategy{})
	if result.FoodFit.Value != nil || result.PurchaseSignal.Value != nil || result.EvidenceConfidence.Value != nil {
		t.Fatal("missing evidence became score zero")
	}
	detail.Evidence = []sourcing.Evidence{{ID: 1, EvidenceInput: sourcing.EvidenceInput{Field: "company_type", Value: "bakery", Label: "inference", BasisEvidenceIDs: []int64{2}}}}
	if Screen(detail, sourcing.Strategy{}).FoodFit.Value != nil {
		t.Fatal("unknown identity scored as buyer")
	}
	detail.Evidence = append(detail.Evidence,
		sourcing.Evidence{ID: 3, EvidenceInput: sourcing.EvidenceInput{Field: "entity_role", Value: "buyer", Label: "inference", BasisEvidenceIDs: []int64{2}}},
		sourcing.Evidence{ID: 4, EvidenceInput: sourcing.EvidenceInput{Field: "products", Value: "whipped cream", Label: "fact", SourceURL: "https://example.invalid/"}})
	unknown := Screen(detail, sourcing.Strategy{})
	if unknown.FoodFit.Value != nil || unknown.PurchaseSignal.Value != nil {
		t.Fatal("identity inference promoted an unconfirmed company to buyer scores")
	}
	detail.Company.EntityRole = "buyer"
	result = Screen(detail, sourcing.Strategy{})
	if result.FoodFit.Value == nil || *result.FoodFit.Value != 60 {
		t.Fatal("inference lost provisional label")
	}
	detail.Company.EntityRole = "forwarder"
	result = Screen(detail, sourcing.Strategy{})
	if !result.Excluded || result.FoodFit.Value != nil {
		t.Fatal("forwarder scored as buyer")
	}
}
func TestScreenCitesRelatedProductsWithoutGuessingHS(t *testing.T) {
	detail := sourcing.CompanyDetail{Company: sourcing.Company{CompanyInput: sourcing.CompanyInput{EntityRole: "buyer"}}, Evidence: []sourcing.Evidence{{ID: 7, EvidenceInput: sourcing.EvidenceInput{Field: "products", Value: "whipped cream equipment", Label: "fact", ImportBatchID: 1, ImportRow: 2}}}}
	result := Screen(detail, sourcing.Strategy{})
	if result.PurchaseSignal.Value == nil || len(result.PurchaseSignal.EvidenceIDs) != 1 || result.PurchaseSignal.EvidenceIDs[0] != 7 {
		t.Fatal("related product citation missing")
	}
	detail.Evidence[0].Field = "hs_codes"
	detail.Evidence[0].Value = "123456"
	if Screen(detail, sourcing.Strategy{}).PurchaseSignal.Value != nil {
		t.Fatal("HS classification guessed")
	}
}
