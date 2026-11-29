package sourcingai

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"testing"
)

func TestFocusedPolicyDoesNotInheritEmailOptoutAndKeepsOtherExclusions(t *testing.T) {
	detail := sourcing.CompanyDetail{Company: sourcing.Company{ID: 1, StrategyID: 1, CompanyInput: sourcing.CompanyInput{EntityRole: "buyer", Country: "US", CompanyType: "bakery"}}, Contacts: []sourcing.Contact{{ID: 1, Suppressed: true, ContactInput: sourcing.ContactInput{Email: "synthetic@example.com", EmailSourceURL: "https://example.com/contact", EmailSourceKind: "company_site"}}}}
	j := job{Input: StartInput{Filters: sourcing.Filters{SchemaVersion: 1, Website: "any", PublicEmail: "any"}}}
	legacy := CompanyResult{}
	if stop, err := updateEvaluation(detail, j, &legacy); err != nil || !stop || legacy.Status != "excluded" {
		t.Fatal("legacy email policy unexpectedly changed", err)
	}
	if Screen(detail, j.Strategy).Excluded {
		t.Fatal("screen applied a hidden email-only exclusion before target evaluation")
	}
	j.Input.TargetChannel = targetWhatsApp
	focused := CompanyResult{}
	if stop, err := updateEvaluation(detail, j, &focused); err != nil || stop || focused.FilterResult.Classification != "matched" {
		t.Fatal("email optout excluded independent WhatsApp research", err)
	}
	for _, alter := range []func(*sourcing.CompanyDetail){
		func(d *sourcing.CompanyDetail) { d.Company.Status = "excluded" },
		func(d *sourcing.CompanyDetail) { d.Company.DomainSuppressed = true },
		func(d *sourcing.CompanyDetail) { d.Company.EntityRole = "forwarder" },
	} {
		copy := detail
		alter(&copy)
		result := CompanyResult{}
		if stop, err := updateEvaluation(copy, j, &result); err != nil || !stop || result.Status != "excluded" {
			t.Fatal("focused policy dropped company/domain/identity exclusion", err)
		}
	}
	j.Input.Filters.Countries = []string{"CA"}
	mismatch := CompanyResult{}
	if stop, err := updateEvaluation(detail, j, &mismatch); err != nil || !stop || mismatch.Status != "filtered_out" {
		t.Fatal("independent channel policy weakened strict country filter", err)
	}
}
