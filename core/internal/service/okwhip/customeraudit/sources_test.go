package customeraudit

import (
	"context"
	"testing"
)

// Findings show where each company came from: the legacy batch column
// first, then the multi-source member and immutable evidence-source tables
// once they exist (the shape of codex/customer-data-management 5652149).
func TestFindingsShowImportSources(t *testing.T) {
	s, db := fixture(t)
	ids := seed(t, db)
	ctx := context.Background()
	exec(t, db, `INSERT INTO okwhip_sourcing_imports(id,strategy_id,strategy_version,source,source_kind,source_name,terms_note,file_name,canonical_payload_sha256,column_mapping,columns,row_count,retrieved_at,created_at,updated_at)
 VALUES(9,1,1,'upload','customs','Synthetic customs','n','customs.csv','h','{}','[]',3,1,1,1),(10,1,1,'upload','open_data','Synthetic open data','n','open.csv','h','{}','[]',2,1,1,1)`)
	exec(t, db, `UPDATE okwhip_sourcing_companies SET import_batch_id=9 WHERE id=?`, ids["a1"])
	run, err := s.CreateRun(ctx, 1, Scope{Kinds: []string{KindCompany}}, "run-key-sources-00001")
	if err != nil {
		t.Fatal(err)
	}
	run = complete(t, s, run.ID)
	acme := byKey(findings(t, s, run.ID, "exact"), "company_exact")
	if got := acme.Sources[ids["a1"]]; len(got) != 1 || got[0].Origin != "company_batch" || got[0].FileName != "customs.csv" {
		t.Fatalf("legacy source: %+v", acme.Sources)
	}
	if len(acme.Sources[ids["a2"]]) != 0 {
		t.Fatal("a company without a batch has no source")
	}

	exec(t, db, `CREATE TABLE okwhip_sourcing_import_members (id BIGSERIAL PRIMARY KEY, batch_id BIGINT NOT NULL, company_id BIGINT NOT NULL, source_row INTEGER NOT NULL, disposition TEXT NOT NULL, content_hash TEXT NOT NULL, created_at BIGINT NOT NULL DEFAULT 1, updated_at BIGINT NOT NULL DEFAULT 1)`)
	exec(t, db, `CREATE TABLE okwhip_sourcing_import_evidence_sources (id BIGSERIAL PRIMARY KEY, member_id BIGINT NOT NULL, company_id BIGINT NOT NULL, batch_id BIGINT NOT NULL, source_row INTEGER NOT NULL, evidence_id BIGINT NOT NULL, created_at BIGINT NOT NULL DEFAULT 1, updated_at BIGINT NOT NULL DEFAULT 1)`)
	exec(t, db, `INSERT INTO okwhip_sourcing_import_members(batch_id,company_id,source_row,disposition,content_hash) VALUES(9,?,1,'legacy',''),(9,?,2,'reused','h'),(10,?,7,'reused','h')`, ids["a1"], ids["a1"], ids["a2"])
	exec(t, db, `INSERT INTO okwhip_sourcing_evidence(company_id,data,created_at,updated_at) VALUES(?,'{"label":"fact","kind":"customs_shipment"}',1,1)`, ids["a1"])
	evidence, _ := db.GetValue(ctx, `SELECT max(id) FROM okwhip_sourcing_evidence`)
	exec(t, db, `INSERT INTO okwhip_sourcing_import_evidence_sources(member_id,company_id,batch_id,source_row,evidence_id) VALUES(1,?,9,1,?)`, ids["a1"], evidence.Int64())

	list, _, err := s.Findings(ctx, FindingQuery{RunID: run.ID, Class: "exact", Kind: KindCompany})
	if err != nil || len(list) != 1 {
		t.Fatalf("findings: %v %v", list, err)
	}
	a1, a2 := list[0].Sources[ids["a1"]], list[0].Sources[ids["a2"]]
	if len(a1) != 1 || a1[0].Origin != "evidence_sources" || a1[0].Rows != 2 || a1[0].FirstRow != 1 || a1[0].Facts != 1 {
		t.Fatalf("multi-source a1: %+v", a1)
	}
	if len(a2) != 1 || a2[0].Origin != "import_members" || a2[0].BatchID != 10 || a2[0].Facts != 0 || a2[0].FileName != "open.csv" {
		t.Fatalf("multi-source a2: %+v", a2)
	}
}
