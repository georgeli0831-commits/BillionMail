package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"fmt"
	"testing"
	"time"
)

func TestPostgresTwentyOneSameSemanticImportsStaySearchable(t *testing.T) {
	s, data, strategy := fixture(t)
	ctx := context.Background()
	in := sourcing.ImportInput{StrategyID: strategy.ID, StrategyVersion: strategy.Version, SourceKind: "manual", SourceName: "Synthetic source", TermsNote: "Synthetic permitted fixture", TermsConfirmed: true, RetrievedAt: time.Now().Unix(), Columns: []string{"Name", "Domain", "Country", "State", "Role", "Type", "Industry", "Products", "HS", "Notes"}, Mapping: map[string]int{"name": 0, "domain": 1, "country": 2, "state": 3, "entity_role": 4, "company_type": 5, "industry": 6, "products": 7, "hs_codes": 8, "notes": 9}, Rows: [][]string{{"Synthetic reusable bakery", "reuse.example.invalid", "US", "CA", "buyer", "bakery", "bakery", "cream dispensers", "123456", "Synthetic source fixture"}}}
	var companyID int64
	for i := 1; i <= 21; i++ {
		a := actor(fmt.Sprintf("reuse-import-%03d", i))
		a.Source = "mcp_rows"
		in.SourceName = fmt.Sprintf("Synthetic source %d", i)
		r, err := data.CommitImport(ctx, in, a)
		if err != nil {
			t.Fatal(err)
		}
		if companyID == 0 {
			companyID = r.CompanyIDs[0]
		}
		if companyID != r.CompanyIDs[0] {
			t.Fatal("duplicate company created")
		}
	}
	for table, want := range map[string]int{"okwhip_sourcing_companies": 1, "okwhip_sourcing_import_members": 21, "okwhip_sourcing_evidence": 10, "okwhip_sourcing_import_fact_keys": 10, "okwhip_sourcing_import_evidence_sources": 210} {
		n, err := s.DB.GetCount(ctx, `SELECT COUNT(*) FROM `+table)
		if err != nil || n != want {
			t.Fatalf("%s=%d want %d (%v)", table, n, want, err)
		}
	}
	detail, err := data.GetCompany(ctx, companyID)
	if err != nil || len(detail.ImportBatches) != 21 || len(detail.Evidence) != 10 {
		t.Fatal("source history missing", err)
	}
	for _, e := range detail.Evidence {
		if e.ImportReferenceInvalid || len(e.ImportSources) != 21 {
			t.Fatalf("fact source history incomplete: %#v", e)
		}
		for i, source := range e.ImportSources {
			if source.SourceName != fmt.Sprintf("Synthetic source %d", i+1) || source.Row != 2 || source.RetrievedAt != in.RetrievedAt {
				t.Fatal("source was overwritten or date lost")
			}
		}
	}
	page, err := s.Start(ctx, input(strategy, 50), actor("reuse-search-after-21"))
	if err != nil || len(page.Hits) != 1 {
		t.Fatal("repeated import broke bounded search", err, page)
	}
	// A new observation time is a distinct fact, even for unchanged values.
	in.RetrievedAt--
	a := actor("reuse-new-observation")
	a.Source = "mcp_rows"
	if _, err := data.CommitImport(ctx, in, a); err != nil {
		t.Fatal(err)
	}
	n, err := s.DB.GetCount(ctx, `SELECT COUNT(*) FROM okwhip_sourcing_evidence`)
	if err != nil || n != 20 {
		t.Fatal("different observation folded", err, n)
	}
	// Owner comments retain their own records and never enter import reuse.
	for i := 0; i < 2; i++ {
		current, err := data.GetCompany(ctx, companyID)
		if err != nil {
			t.Fatal(err)
		}
		_, err = data.AddEvidence(ctx, companyID, current.Company.Version, sourcing.EvidenceInput{Field: "notes", Value: "Synthetic owner comment", Kind: "owner_note", Label: "fact", SourceURL: "https://reuse.example.invalid/owner", Excerpt: "Synthetic owner comment", RetrievedAt: in.RetrievedAt}, actor(fmt.Sprintf("owner-note-%d", i)))
		if err != nil {
			t.Fatal(err)
		}
	}
	n, err = s.DB.GetCount(ctx, `SELECT COUNT(*) FROM okwhip_sourcing_evidence WHERE data->>'kind'='owner_note'`)
	if err != nil || n != 2 {
		t.Fatal("owner notes folded", err, n)
	}
}
