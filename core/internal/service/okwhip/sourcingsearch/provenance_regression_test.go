package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"strings"
	"testing"
	"time"
)

func TestIDNAndProductCitationNormalization(t *testing.T) {
	r := sample()
	r.company.Domain = "xn--bcher-kva.example"
	r.evidence = []sourcing.Evidence{fact("domain", "bücher.example", 1)}
	f := filters()
	f.Website = "required"
	f.MinEvidenceCompleteness = 100
	hit := evaluate(r, f, []string{"domain"})
	if hit.Classification != "matched" || hit.EvidenceCompleteness != 100 || hit.Conditions[0].EvidenceStatus != "cited" || r.evidence[0].Value != "bücher.example" {
		t.Fatalf("IDN fact not preserved/cited: %#v", hit)
	}
	r = sample()
	r.company.Products = []string{"a", "b c"}
	r.evidence = []sourcing.Evidence{fact("products", "a b; c", 2)}
	if evidenceCompleteness(r, []string{"products"}) != 0 {
		t.Fatal("different product groupings were conflated as the same sourced value")
	}
	r.company.Products = []string{"a b", "c"}
	if evidenceCompleteness(r, []string{"products"}) != 100 {
		t.Fatal("same imported product grouping lost its citation")
	}
}

func TestPublicEmailPresenceAndCurrentRecordTime(t *testing.T) {
	r := sample()
	r.contacts = []sourcing.Contact{{ID: 3, CreatedAt: 100, UpdatedAt: 200, ContactInput: sourcing.ContactInput{Email: "public@synthetic.example.invalid", EmailSourceURL: "https://synthetic.example.invalid/new-contact", EmailSourceKind: "company_site", VerificationStatus: "invalid"}}}
	f := filters()
	f.PublicEmail = "required"
	hit := evaluate(r, f, nil)
	if hit.Classification != "matched" || !strings.Contains(hit.Conditions[0].Reason, "无效") || hit.Conditions[0].Evidence[0].RecordedAt != 200 || hit.Conditions[0].Evidence[0].RetrievedAt != 0 {
		t.Fatalf("publication, validity or record time conflated: %#v", hit)
	}
	f.PublicEmail = "missing"
	if evaluate(r, f, nil).Classification != "failed" {
		t.Fatal("invalid published address was reported as no public-email record")
	}
}

func TestPostgresUpdatedSourceTimeAndIDNCompleteness(t *testing.T) {
	s, data, strategy := fixture(t)
	ctx := context.Background()
	company := sourcing.CompanyInput{Name: "Synthetic IDN", Domain: "bücher.example", Country: "US", EntityRole: "buyer", CompanyType: "distributor_wholesale"}
	detail, err := data.CreateCompany(ctx, strategy.ID, strategy.Version, company, actor("candidate-idn-provenance"))
	if err != nil {
		t.Fatal(err)
	}
	evidence := sourcing.EvidenceInput{Field: "domain", Value: "bücher.example", Kind: "web_page", SourceURL: "https://synthetic.example.invalid/about", RetrievedAt: time.Now().Unix(), Excerpt: "bücher.example", Label: "fact"}
	detail, err = data.AddEvidence(ctx, detail.Company.ID, detail.Company.Version, evidence, actor("idn-domain-fact"))
	if err != nil {
		t.Fatal(err)
	}
	contact := sourcing.ContactInput{Email: "public@synthetic.example.invalid", EmailSourceURL: "https://synthetic.example.invalid/contact-old", EmailSourceKind: "company_site", VerificationStatus: "none"}
	detail, err = data.AddContact(ctx, detail.Company.ID, detail.Company.Version, contact, actor("public-contact-old"))
	if err != nil {
		t.Fatal(err)
	}
	exec(t, s.DB, `UPDATE okwhip_sourcing_contacts SET created_at=100,updated_at=200 WHERE id=?`, detail.Contacts[0].ID)
	contact.EmailSourceURL = "https://synthetic.example.invalid/contact-new"
	contact.VerificationStatus = "invalid"
	detail, err = data.AddContact(ctx, detail.Company.ID, detail.Company.Version, contact, actor("public-contact-new"))
	if err != nil {
		t.Fatal(err)
	}
	strategy.Config.RequiredFields = []string{"domain"}
	strategy, err = data.UpdateStrategy(ctx, strategy.ID, strategy.Version, strategy.Name, strategy.Config, "active", actor("strategy-idn-domain-only"))
	if err != nil {
		t.Fatal(err)
	}
	request := input(strategy, 50)
	request.Filters.Website = "required"
	request.Filters.PublicEmail = "required"
	request.Filters.MinEvidenceCompleteness = 100
	page, err := s.Start(ctx, request, actor("search-idn-updated-source"))
	if err != nil || len(page.Hits) != 1 || page.Hits[0].EvidenceCompleteness != 100 {
		t.Fatalf("source search: %#v %v", page, err)
	}
	found := false
	for _, item := range page.Hits[0].Conditions {
		if item.Field == "public_email" {
			found = true
			if len(item.Evidence) != 1 || item.Evidence[0].SourceURL != contact.EmailSourceURL || item.Evidence[0].RecordedAt <= 200 || item.Evidence[0].RetrievedAt != 0 || !strings.Contains(item.Reason, "无效") {
				t.Fatalf("new URL got backdated/verified: %#v", item)
			}
		}
	}
	if !found {
		t.Fatal("public-email condition missing")
	}
}
