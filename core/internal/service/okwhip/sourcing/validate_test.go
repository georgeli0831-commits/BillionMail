package sourcing

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func testConfig() StrategyConfig {
	return StrategyConfig{GroupID: 1, Products: []string{"cream dispensers"}, AllowedSources: []string{"customs", "manual"}, MaxCompanies: 1000, MaxQueries: 10, MaxPages: 10, MaxModelCalls: 10, MaxTokens: 10000, ReviewMode: "owner", Filters: Filters{SchemaVersion: 1, Website: "any", PublicEmail: "any"}}
}

func testActor(key string) Actor {
	return Actor{ID: 1, Label: "ui:synthetic", Source: "ui", Owner: true, IdempotencyKey: key}
}

func testCompany(name string) CompanyInput {
	return CompanyInput{Name: name, Domain: "synthetic.example.invalid", Country: "US", State: "CA", EntityRole: "buyer", CompanyType: "distributor_wholesale"}
}

func testContact(email string) ContactInput {
	return ContactInput{Name: "Synthetic", Email: email, EmailSourceKind: "owner_entered", EmailSourceURL: "https://synthetic.example.invalid/contact", VerificationStatus: "valid", Checker: "owner", CheckedAt: time.Now().Unix()}
}

func testImport() ImportInput {
	return ImportInput{StrategyID: 1, StrategyVersion: 1, SourceKind: "customs", SourceName: "Synthetic permitted export", TermsNote: "Synthetic data; owner permitted export", TermsConfirmed: true, Columns: []string{"Company", "Domain", "Email", "Role"}, Mapping: map[string]int{"name": 0, "domain": 1, "email": 2, "entity_role": 3}, Rows: [][]string{{"Synthetic Bakery", "synthetic.example.invalid", "public@synthetic.example.invalid", "buyer"}}, RetrievedAt: time.Now().Unix()}
}

func TestValidationBoundaries(t *testing.T) {
	config := testConfig()
	if err := ValidateConfigInput("Synthetic", config); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		edit func(*Filters)
	}{
		{"schema", func(f *Filters) { f.SchemaVersion = 999 }},
		{"keywords", func(f *Filters) { f.IncludeAll = make([]Keyword, 21) }},
		{"term_length", func(f *Filters) { f.IncludeAny = []Keyword{{Term: strings.Repeat("中", 101), Match: "exact"}} }},
		{"match", func(f *Filters) { f.Exclude = []Keyword{{Term: "x", Match: "invented"}} }},
		{"range", func(f *Filters) { f.Purchase.From, f.Purchase.To = "2026-03-02", "2026-03-01" }},
		{"date", func(f *Filters) { f.Purchase.From = "2026-02-30" }},
		{"completeness", func(f *Filters) { f.MinEvidenceCompleteness = 101 }},
		{"type", func(f *Filters) { f.CompanyTypes = []string{"unknown"} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			filters := config.Filters
			tc.edit(&filters)
			if ValidateFilters(filters) == nil {
				t.Fatal("invalid filters accepted")
			}
		})
	}
	for _, domain := range []string{"localhost", "127.0.0.1", "169.254.169.254", "internal.local", "a.internal", "https://example.invalid/path", "example.invalid/path"} {
		input := testCompany("Synthetic")
		input.Domain = domain
		if _, err := validateCompany(input); err == nil {
			t.Fatalf("bad domain accepted: %s", domain)
		}
	}
	for _, value := range []string{"http://example.invalid", "https://user@example.invalid", "https://127.0.0.1/a", "https://localhost/a", "https://example.invalid:8080", "https://example.invalid/#fragment"} {
		if sourceURL(value) {
			t.Fatalf("bad source accepted: %s", value)
		}
	}
	contact := testContact("Public@SYNTHETIC.example.invalid")
	checked, err := validateContact(contact)
	if err != nil || checked.Email != "public@synthetic.example.invalid" {
		t.Fatalf("normalization: %#v %v", checked, err)
	}
	contact.Checker = ""
	if _, err := validateContact(contact); err == nil {
		t.Fatal("valid status without verification details accepted")
	}
}

func TestImportValidationAndHash(t *testing.T) {
	actor := testActor("synthetic-key")
	actor.Source = "mcp_rows"
	input := testImport()
	rows, preview, err := validateImport(input, actor)
	if err != nil || len(rows) != 1 || len(preview.Errors) != 0 || rows[0].Contact.VerificationStatus != "none" || len(preview.CanonicalPayloadSHA256) != 64 {
		t.Fatalf("valid import: %#v %v", preview, err)
	}
	if strings.Contains(marshal(preview), `"samples":null`) {
		t.Fatal("null samples")
	}
	input.Rows[0][0] = "Changed"
	_, second, err := validateImport(input, actor)
	if err != nil || preview.CanonicalPayloadSHA256 == second.CanonicalPayloadSHA256 {
		t.Fatal("canonical payload hash did not change")
	}
	for _, tc := range []struct {
		name string
		edit func(*ImportInput)
	}{
		{"mapping", func(i *ImportInput) { i.Mapping["email"] = 99 }},
		{"unknown_field", func(i *ImportInput) { i.Mapping["verification_status"] = 1 }},
		{"missing_name", func(i *ImportInput) { delete(i.Mapping, "name") }},
		{"width", func(i *ImportInput) { i.Rows[0] = append(i.Rows[0], "extra") }},
		{"oversized_cell", func(i *ImportInput) { i.Rows[0][0] = strings.Repeat("中", 2001) }},
		{"mcp_file_claim", func(i *ImportInput) { i.ClientDeclaredSHA256 = strings.Repeat("a", 64) }},
		{"terms", func(i *ImportInput) { i.TermsConfirmed = false }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := testImport()
			tc.edit(&candidate)
			if _, _, err := validateImport(candidate, actor); err == nil {
				t.Fatal("invalid import accepted")
			}
		})
	}
	input = testImport()
	input.Rows = make([][]string, 101)
	for index := range input.Rows {
		input.Rows[index] = []string{"", "", "", ""}
	}
	_, preview, err = validateImport(input, actor)
	if err != nil || len(preview.Errors) != 100 || preview.ErrorsTotal != 101 || !preview.ErrorsTruncated || len(preview.Samples) != 0 {
		t.Fatalf("row error bounds: %#v %v", preview, err)
	}
	encoded, _ := json.Marshal(preview.Errors)
	if strings.Contains(string(encoded), "Synthetic") {
		t.Fatal("raw file values leaked into errors")
	}
	actor.Source = "browser_file"
	input = testImport()
	input.FileName, input.ClientDeclaredSHA256 = "synthetic.xls", strings.Repeat("b", 64)
	if _, _, err := validateImport(input, actor); err != nil {
		t.Fatal(err)
	}
	actor.Source = "mcp_rows"
	input = testImport()
	input.Columns = []string{"Company", "A", "B", "C", "D"}
	input.Mapping = map[string]int{"name": 0}
	input.Rows = make([][]string, 1000)
	for index := range input.Rows {
		input.Rows[index] = []string{strings.Repeat("a", 1000), strings.Repeat("b", 1000), strings.Repeat("c", 1000), strings.Repeat("d", 1000), strings.Repeat("e", 1000)}
	}
	if _, _, err := validateImport(input, actor); err == nil {
		t.Fatal("four MiB canonical payload limit was not enforced")
	}
}
