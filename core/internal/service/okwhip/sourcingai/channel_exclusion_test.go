package sourcingai

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"testing"
)

func TestCulinaryScreenExcludesUnsuitableChannelsBeforeScores(t *testing.T) {
	for _, channel := range []string{"Smoke shop", "vape shop", "head shop", "Smoke & Vape store", "headshop", "电子烟店", "烟店"} {
		t.Run(channel, func(t *testing.T) {
			detail := sourcing.CompanyDetail{Company: sourcing.Company{CompanyInput: sourcing.CompanyInput{EntityRole: "buyer", CompanyType: "bakery"}}, Evidence: []sourcing.Evidence{
				{ID: 1, EvidenceInput: sourcing.EvidenceInput{Field: "company_type", Value: channel, Label: "fact", SourceURL: "https://synthetic.example.org/about"}},
				{ID: 2, EvidenceInput: sourcing.EvidenceInput{Field: "products", Value: "whipped cream equipment", Label: "fact", SourceURL: "https://synthetic.example.org/products"}},
			}}
			result := Screen(detail, sourcing.Strategy{})
			if !result.Excluded || result.FoodFit.Value != nil || result.PurchaseSignal.Value != nil {
				t.Fatal("unsuitable channel recommended/scored")
			}
		})
	}
}
