package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"testing"
)

func TestWhatsAppEvaluationDoesNotInheritMailboxOptOut(t *testing.T) {
	detail := sourcing.CompanyDetail{Company: sourcing.Company{CompanyInput: sourcing.CompanyInput{Name: "Synthetic Bakery", EntityRole: "buyer", Country: "US", CompanyType: "bakery"}}, Contacts: []sourcing.Contact{{ID: 1, Suppressed: true, ContactInput: sourcing.ContactInput{Email: "synthetic@example.invalid", EmailSourceURL: "https://example.invalid/contact", EmailSourceKind: "company_site"}}}}
	f := filters()
	email, _, _, err := EvaluateCompany(detail, f, nil)
	if err != nil || email.Classification != "excluded" {
		t.Fatal("email safety changed")
	}
	wa, _, _, err := EvaluateWhatsAppCompany(detail, f, nil)
	if err != nil || wa.Classification != "matched" || !wa.ContactSuppressed {
		t.Fatal("mailbox opt-out became channel opt-out", wa, err)
	}
	f.Countries = []string{"CA"}
	wa, _, _, _ = EvaluateWhatsAppCompany(detail, f, nil)
	if wa.Classification != "failed" {
		t.Fatal("strict country mismatch hidden")
	}
	f = filters()
	detail.Company.DomainSuppressed = true
	wa, _, _, _ = EvaluateWhatsAppCompany(detail, f, nil)
	if wa.Classification != "excluded" {
		t.Fatal("domain ban bypassed")
	}
	detail.Company.DomainSuppressed = false
	detail.Company.Status = "excluded"
	wa, _, _, _ = EvaluateWhatsAppCompany(detail, f, nil)
	if wa.Classification != "excluded" {
		t.Fatal("company exclusion bypassed")
	}
}
