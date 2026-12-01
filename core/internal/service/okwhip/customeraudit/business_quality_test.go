package customeraudit

// Independent review of fdaeacd, H4 and the D1 multi-source P2:
// basic format checks are not business quality, and a fact linked only
// through the immutable multi-source table is a sourced fact.

import (
	"context"
	"testing"
)

func qualityReasons(t *testing.T, s *Store, runID int64) map[int64][]string {
	t.Helper()
	out := map[int64][]string{}
	for _, f := range findings(t, s, runID, "quality") {
		for _, m := range f.Members {
			out[m.ID] = f.Reasons
		}
	}
	return out
}

func TestBusinessClassificationIsReviewedNotJustFormat(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	exec(t, db, `INSERT INTO okwhip_sourcing_strategies(id,name,config,created_at,updated_at) VALUES(1,'s','{}',1,1)`)
	exec(t, db, `INSERT INTO okwhip_sourcing_strategy_versions(strategy_id,version,name,status,config,created_at,updated_at)
 VALUES(1,1,'s','active','{"filters":{"countries":["US"],"company_types":["bakery"]}}',1,1)`)
	fact := func(company int64, field, label string) {
		exec(t, db, `INSERT INTO okwhip_sourcing_evidence(company_id,data,created_at,updated_at) VALUES(?,jsonb_build_object('field',?::text,'value','v','label',?::text,'kind','web_page','source_url','https://example.invalid/'||?::text,'retrieved_at',5),1,1)`, company, field, label, field)
	}
	// The reviewer's single: website, basic sourced evidence, but type unknown
	// and no industry or products. Before: completed with quality=0.
	single := company(t, db, "Basic Only", "basic.example", `{"country":"US","state":"CA","company_type":"unknown"}`)
	fact(single, "name", "fact")
	fact(single, "domain", "fact")
	// Classified, but nothing sourced (industry only inferred) and not the
	// strategy's company type.
	cafe := company(t, db, "Corner Cafe", "corner.example", `{"country":"US","state":"CA","company_type":"cafe","industry":"Food service","products":["cream chargers"]}`)
	fact(cafe, "name", "fact")
	fact(cafe, "industry", "inference")
	// Fully classified, sourced and matching: no business issue.
	bakery := company(t, db, "Oven Bakery", "oven.example", `{"country":"US","state":"CA","company_type":"bakery","industry":"Food service","products":["cream chargers"]}`)
	for _, field := range []string{"company_type", "industry", "products"} {
		fact(bakery, field, "fact")
	}

	run, err := s.CreateRun(ctx, 1, Scope{Kinds: []string{KindCompany}}, "run-key-business-0001")
	if err != nil {
		t.Fatal(err)
	}
	run = complete(t, s, run.ID)
	got := qualityReasons(t, s, run.ID)
	want := map[int64][]string{
		single: {"unclassified_company_type", "missing_industry", "missing_products", "strategy_unverified"},
		cafe:   {"unsourced_company_type", "unsourced_industry", "unsourced_products", "strategy_mismatch"},
	}
	for id, reasons := range want {
		for _, reason := range reasons {
			if !containsString(got[id], reason) {
				t.Fatalf("company %d must report %s: %v", id, reason, got[id])
			}
		}
		for _, basic := range []string{"no_evidence", "evidence_without_source", "missing_website"} {
			if containsString(got[id], basic) {
				t.Fatalf("company %d: basic evidence is complete, %s is wrong: %v", id, basic, got[id])
			}
		}
	}
	if reasons, ok := got[bakery]; ok {
		t.Fatalf("a sourced, matching company has no business issue: %v", reasons)
	}
	if run.Quality != 2 {
		t.Fatalf("quality count: %d", run.Quality)
	}
	// Nothing was filled in: the unknown type stays unknown.
	if v, _ := db.GetValue(ctx, `SELECT data->>'company_type' FROM okwhip_sourcing_companies WHERE id=?`, single); v.String() != "unknown" {
		t.Fatal("classification was changed")
	}
}

func TestMultiSourceLinkedFactIsSourced(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	exec(t, db, `INSERT INTO okwhip_sourcing_strategies(id,name,config,created_at,updated_at) VALUES(1,'s','{}',1,1)`)
	exec(t, db, `INSERT INTO okwhip_sourcing_imports(id,strategy_id,strategy_version,source,source_kind,source_name,terms_note,file_name,canonical_payload_sha256,column_mapping,columns,row_count,retrieved_at,created_at,updated_at)
 VALUES(9,1,1,'upload','customs','Synthetic customs','n','customs.csv','h','{}','[]',3,7,1,1)`)
	id := company(t, db, "Linked Importer", "linked.example", `{"country":"US","state":"CA","company_type":"importer","industry":"Food","products":["cream chargers"]}`)
	member, err := db.GetValue(ctx, `INSERT INTO okwhip_sourcing_import_members(batch_id,company_id,source_row,disposition,content_hash,created_at,updated_at) VALUES(9,?,2,'created','h',1,1) RETURNING id`, id)
	if err != nil {
		t.Fatal(err)
	}
	// Canonical fact: no legacy import_batch_id, no URL; the only source is the
	// immutable link (FK and immutability triggers from the real schema).
	evidence, err := db.GetValue(ctx, `INSERT INTO okwhip_sourcing_evidence(company_id,data,created_at,updated_at) VALUES(?,'{"field":"products","value":"cream chargers","label":"fact","kind":"customs_shipment","retrieved_at":7}',1,1) RETURNING id`, id)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, db, `INSERT INTO okwhip_sourcing_import_evidence_sources(member_id,company_id,batch_id,source_row,evidence_id,created_at,updated_at) VALUES(?,?,9,2,?,1,1)`, member.Int64(), id, evidence.Int64())
	other := company(t, db, "Unlinked Importer", "unlinked.example", `{"country":"US","state":"CA","company_type":"importer","industry":"Food","products":["cream chargers"]}`)
	exec(t, db, `INSERT INTO okwhip_sourcing_evidence(company_id,data,created_at,updated_at) VALUES(?,'{"field":"products","value":"cream chargers","label":"fact","kind":"customs_shipment","retrieved_at":7}',1,1)`, other)

	run, err := s.CreateRun(ctx, 1, Scope{Kinds: []string{KindCompany}}, "run-key-linked-00001")
	if err != nil {
		t.Fatal(err)
	}
	run = complete(t, s, run.ID)
	got := qualityReasons(t, s, run.ID)
	if containsString(got[id], "evidence_without_source") || containsString(got[id], "unsourced_products") {
		t.Fatalf("a linked fact was reported as unsourced: %v", got[id])
	}
	if !containsString(got[other], "evidence_without_source") || !containsString(got[other], "unsourced_products") {
		t.Fatalf("an unlinked fact without a source must still be reported: %v", got[other])
	}
}
