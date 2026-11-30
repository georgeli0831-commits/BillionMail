package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"strings"
	"testing"
)

func filters() sourcing.Filters {
	return sourcing.Filters{SchemaVersion: 1, Website: "any", PublicEmail: "any"}
}

func sample() record {
	return record{company: sourcing.Company{ID: 1, Version: 1, CompanyInput: sourcing.CompanyInput{Name: "Synthetic Cream Dispenser Distributor", Domain: "synthetic.example.invalid", Country: "US", State: "CA", EntityRole: "buyer", CompanyType: "distributor_wholesale", Products: []string{"cream dispensers"}, ShipmentDate: "2026-10-20", ShipmentCount: 12}, Status: "candidate"}, evidence: []sourcing.Evidence{}, contacts: []sourcing.Contact{}}
}

func fact(field, value string, id int64) sourcing.Evidence {
	return sourcing.Evidence{ID: id, CompanyID: 1, EvidenceInput: sourcing.EvidenceInput{Field: field, Value: value, Kind: "web_page", SourceURL: "https://synthetic.example.invalid/about", RetrievedAt: 1000, Label: "fact"}}
}

func TestKeywordMatchingSemantics(t *testing.T) {
	for _, tc := range []struct {
		value, term string
		want        bool
	}{
		{"Cream Dispenser", "cream dispenser", true}, {"customer", "US", false}, {"creamers", "cream", false}, {"café supplies", "café", true}, {"caféteria", "café", false}, {"奶油供应商", "奶油", true},
	} {
		if exactPhrase(tc.value, tc.term) != tc.want {
			t.Fatalf("exact %q in %q", tc.term, tc.value)
		}
	}
	for _, tc := range []struct {
		left, right string
		want        bool
	}{{"bakeries", "bakery", true}, {"cream", "creams", true}, {"bakery", "bakary", true}, {"bakery", "bakrey", false}, {"cafe", "caff", false}, {"12345", "12346", false}, {"x", "", false}} {
		if closeWord(tc.left, tc.right) != tc.want {
			t.Fatalf("fuzzy %q %q", tc.left, tc.right)
		}
	}
	f := filters()
	f.IncludeAny = []sourcing.Keyword{{Term: "not present", Match: "exact"}, {Term: "dispenser", Match: "fuzzy"}}
	hit := evaluate(sample(), f, nil)
	if hit.Classification != "matched" || len(hit.Conditions) != 2 || hit.Conditions[0].Status != "failed" || hit.Conditions[1].Status != "matched" {
		t.Fatalf("OR keywords: %#v", hit)
	}
	f.IncludeAll = []sourcing.Keyword{{Term: "not present", Match: "exact"}}
	if evaluate(sample(), f, nil).Classification != "failed" {
		t.Fatal("all-keyword failure ignored")
	}
	f = filters()
	f.IncludeAll = []sourcing.Keyword{{Term: "cream", Match: "exact"}}
	f.Exclude = []sourcing.Keyword{{Term: "distributor", Match: "exact"}}
	if evaluate(sample(), f, nil).Classification != "excluded" {
		t.Fatal("exclusion did not take precedence")
	}
}

func TestUnknownsCitationsAndAvailability(t *testing.T) {
	r := sample()
	r.company.Country = ""
	f := filters()
	f.Countries = []string{"US"}
	if hit := evaluate(r, f, nil); hit.Classification != "unknown" || hit.Conditions[0].EvidenceStatus != "unknown" {
		t.Fatalf("unknown geography: %#v", hit)
	}
	r = sample()
	f = filters()
	f.Countries = []string{"US"}
	hit := evaluate(r, f, nil)
	if hit.Classification != "matched" || hit.Conditions[0].EvidenceStatus != "uncited" {
		t.Fatal("manual record matched as a verified fact")
	}
	r.evidence = []sourcing.Evidence{fact("country", "US", 10)}
	hit = evaluate(r, f, nil)
	if hit.Conditions[0].EvidenceStatus != "cited" || hit.Conditions[0].Evidence[0].ID != 10 {
		t.Fatal("field-specific citation missing")
	}
	r.evidence[0].Value = "CA"
	if evaluate(r, f, nil).Conditions[0].EvidenceStatus != "uncited" {
		t.Fatal("stale evidence claimed as current value source")
	}
	f = filters()
	f.Website = "required"
	r.company.Domain = ""
	if evaluate(r, f, nil).Classification != "unknown" {
		t.Fatal("missing website treated as known failure")
	}
	f.Website = "missing"
	hit = evaluate(r, f, nil)
	if hit.Classification != "matched" || !strings.Contains(hit.Conditions[0].Reason, "不代表公司没有") {
		t.Fatal("record-only missing filter not explicit")
	}
	f = filters()
	f.PublicEmail = "required"
	r.contacts = []sourcing.Contact{{ID: 3, CreatedAt: 100, ContactInput: sourcing.ContactInput{Email: "public@synthetic.example.invalid", EmailSourceURL: "https://synthetic.example.invalid/contact", EmailSourceKind: "vendor", VerificationStatus: "valid"}}}
	if evaluate(r, f, nil).Classification != "unknown" {
		t.Fatal("vendor verification was treated as company publication")
	}
	r.contacts[0].EmailSourceKind = "company_site"
	r.contacts[0].VerificationStatus = "none"
	hit = evaluate(r, f, nil)
	if hit.Classification != "matched" || hit.Conditions[0].Evidence[0].RetrievedAt != 0 || hit.Conditions[0].Evidence[0].RecordedAt != 100 {
		t.Fatal("publication and verification/time were conflated")
	}
}

func TestPurchaseWindowUnsupportedAndCompleteness(t *testing.T) {
	r := sample()
	f := filters()
	f.Purchase.MinShipments = 10
	if evaluate(r, f, nil).Classification != "matched" {
		t.Fatal("aggregate count not applied")
	}
	f.Purchase.From = "2026-01-01"
	f.Purchase.MinShipments = 999
	hit := evaluate(r, f, nil)
	if hit.Classification != "matched" || hit.Conditions[len(hit.Conditions)-1].Status != "unsupported" {
		t.Fatalf("window aggregate falsely applied: %#v", hit)
	}
	_, unsupported := applied(f)
	if len(unsupported) != 1 || unsupported[0] != "purchase.min_shipments_in_window" {
		t.Fatal("unsupported condition dropped")
	}
	r.evidence = []sourcing.Evidence{fact("name", r.company.Name, 1), fact("domain", r.company.Domain, 2)}
	if n := evidenceCompleteness(r, []string{"name", "website", "domain", "country"}); n != 66 {
		t.Fatalf("cited completeness=%d", n)
	}
	f = filters()
	f.MinEvidenceCompleteness = 80
	if evaluate(r, f, nil).Classification != "failed" {
		t.Fatal("uncited fields raised completeness")
	}
}

func TestExclusionsAndCorpusLimits(t *testing.T) {
	for _, channel := range []string{"Smoke shop", "vape shop", "head shop", "Smoke & Vape store", "电子烟店"} {
		r := sample()
		r.evidence = []sourcing.Evidence{fact("company_type", channel, 1)}
		if evaluate(r, filters(), nil).Classification != "excluded" {
			t.Fatalf("unsuitable channel survived search: %s", channel)
		}
	}
	for _, role := range []string{"forwarder", "broker"} {
		r := sample()
		r.company.EntityRole = role
		if evaluate(r, filters(), nil).Classification != "excluded" {
			t.Fatal("non-buyer survived")
		}
	}
	r := sample()
	r.evidence = []sourcing.Evidence{fact("products", "recreational N2O", 1)}
	if evaluate(r, filters(), nil).Classification != "excluded" {
		t.Fatal("explicit misuse fact survived")
	}
	r.evidence[0].Value = "party catering"
	if evaluate(r, filters(), nil).Classification != "matched" {
		t.Fatal("ambiguous culinary category excluded")
	}
	r = sample()
	r.company.EntityRole = "unknown"
	if evaluate(r, filters(), nil).Classification != "unknown" {
		t.Fatal("unknown identity treated as buyer")
	}
	r = sample()
	for index := 0; index < 10; index++ {
		r.evidence = append(r.evidence, fact("additional", strings.Repeat("a", 2000), int64(index+1)))
	}
	r.evidence = append(r.evidence, fact("additional", "late keyword", 50))
	f := filters()
	f.IncludeAll = []sourcing.Keyword{{Term: "late keyword", Match: "exact"}}
	hit := evaluate(r, f, nil)
	if !hit.CorpusTruncated || hit.Classification != "unknown" {
		t.Fatalf("truncated corpus silently failed: %#v", hit)
	}
}
