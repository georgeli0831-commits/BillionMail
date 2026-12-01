package sourcing

import (
	"context"
	"testing"
)

func TestPostgresImportFactLinksAreImmutableAndCompanyRowBound(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	strategy := createStrategy(t, s, "fact-link-strategy")
	in := testImport()
	in.StrategyID = strategy.ID
	in.Rows = append(in.Rows, []string{"Synthetic different company", "different.example.invalid", "public@different.example.invalid", "buyer"})
	a := testActor("fact-link-import")
	a.Source = "mcp_rows"
	first, err := s.CommitImport(ctx, in, a)
	if err != nil {
		t.Fatal(err)
	}
	d1, err := s.GetCompany(ctx, first.CompanyIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	d2, err := s.GetCompany(ctx, first.CompanyIDs[1])
	if err != nil {
		t.Fatal(err)
	}
	m1, err := s.DB.GetOne(ctx, `SELECT id FROM okwhip_sourcing_import_members WHERE batch_id=? AND source_row=2`, first.BatchID)
	if err != nil {
		t.Fatal(err)
	}
	insert := `INSERT INTO okwhip_sourcing_import_evidence_sources(member_id,company_id,batch_id,source_row,evidence_id,created_at,updated_at) VALUES(?,?,?,?,?,1,1)`
	for _, args := range [][]any{
		{m1["id"].Int64(), d1.Company.ID, first.BatchID, 3, d1.Evidence[0].ID},
		{m1["id"].Int64(), d1.Company.ID, first.BatchID, 2, d2.Evidence[0].ID},
	} {
		if _, err := s.DB.Exec(ctx, insert, args...); err == nil {
			t.Fatal("foreign row/company source accepted")
		}
	}
	for _, query := range []string{`UPDATE okwhip_sourcing_import_evidence_sources SET source_row=source_row`, `DELETE FROM okwhip_sourcing_import_evidence_sources`} {
		if _, err := s.DB.Exec(ctx, query); err == nil {
			t.Fatal("immutable source link mutated")
		}
	}
	// Same company, new observation: neither API nor DB can attribute the old
	// fact to the new observation's batch.
	in.Rows = in.Rows[:1]
	in.RetrievedAt--
	a.IdempotencyKey = "fact-link-new-date"
	second, err := s.CommitImport(ctx, in, a)
	if err != nil {
		t.Fatal(err)
	}
	m2, err := s.DB.GetOne(ctx, `SELECT id FROM okwhip_sourcing_import_members WHERE batch_id=? AND source_row=2`, second.BatchID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(ctx, insert, m2["id"].Int64(), d1.Company.ID, second.BatchID, 2, d1.Evidence[0].ID); err == nil {
		t.Fatal("different observation source forged")
	}
	old := d1.Evidence[0].EvidenceInput
	old.ImportBatchID = second.BatchID
	current, err := s.GetCompany(ctx, d1.Company.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddEvidence(ctx, d1.Company.ID, current.Company.Version, old, testActor("forged-fact-date")); err == nil {
		t.Fatal("API accepted wrong fact observation provenance")
	}
}
