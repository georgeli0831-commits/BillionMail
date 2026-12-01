package customeraudit

// Independent review of fdaeacd, H4 and the D1 multi-source P2:
// basic format checks are not business quality, and a fact linked only
// through the immutable multi-source table is a sourced fact.

import (
	"context"
	"encoding/json"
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
	// Each fact's value agrees with the record (values are compared since the
	// fact value conflict review).
	for field, value := range map[string]string{"company_type": "bakery", "industry": "Food service", "products": "cream chargers"} {
		exec(t, db, `INSERT INTO okwhip_sourcing_evidence(company_id,data,created_at,updated_at) VALUES(?,jsonb_build_object('field',?::text,'value',?::text,'label','fact','kind','web_page','source_url','https://example.invalid/'||?::text,'retrieved_at',5),1,1)`, bakery, field, value, field)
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

// Review of b88b9c1: a sourced fact was treated as a boolean per field, so a
// company recorded as bakery / Bakery / cream whose sourced facts say cafe /
// Automotive manufacturing / diesel engines passed with quality=0. The value
// is now compared; a contradiction is a conflict for manual review, and the
// finding lists each evidence id, value, label and verdict. Nothing is
// overwritten.
func TestSourcedFactValueConflictIsReviewed(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	exec(t, db, `INSERT INTO okwhip_sourcing_strategies(id,name,config,created_at,updated_at) VALUES(1,'s','{}',1,1)`)
	exec(t, db, `INSERT INTO okwhip_sourcing_strategy_versions(strategy_id,version,name,status,config,created_at,updated_at)
 VALUES(1,1,'s','active','{"filters":{"countries":["US"],"company_types":["bakery"]}}',1,1)`)
	fact := func(company int64, field, value, label string) int64 {
		id, err := db.GetValue(ctx, `INSERT INTO okwhip_sourcing_evidence(company_id,data,created_at,updated_at) VALUES(?,jsonb_build_object('field',?::text,'value',?::text,'label',?::text,'kind','web_page','source_url','https://example.invalid/'||?::text,'retrieved_at',5),1,1) RETURNING id`, company, field, value, label, field)
		if err != nil {
			t.Fatal(err)
		}
		return id.Int64()
	}
	data := `{"country":"US","state":"CA","company_type":"bakery","industry":"Bakery","products":["cream"]}`
	bad := company(t, db, "Mixed Up Bakery", "mixed.example", data)
	cafeID := fact(bad, "company_type", "cafe", "fact")
	autoID := fact(bad, "industry", "Automotive manufacturing", "fact")
	dieselID := fact(bad, "products", "diesel engines", "fact")
	guessID := fact(bad, "industry", "Bakery", "inference") // an inference never confirms
	// Agreeing facts, one extra sourced product and a non-matching HS code:
	// not a conflict.
	good := company(t, db, "Agreeing Bakery", "agree.example", data)
	fact(good, "company_type", "Bakery", "fact")
	fact(good, "industry", "bakery", "fact")
	fact(good, "products", "whipped cream", "fact")
	fact(good, "products", "napkins", "fact")
	fact(good, "hs_codes", "4818", "fact")
	before, _ := db.GetAll(ctx, `SELECT id,data::text AS data,updated_at FROM okwhip_sourcing_evidence ORDER BY id`)
	companiesBefore, _ := db.GetAll(ctx, `SELECT id,data::text AS data,updated_at FROM okwhip_sourcing_companies ORDER BY id`)

	run, err := s.CreateRun(ctx, 1, Scope{Kinds: []string{KindCompany}}, "run-key-conflict-0001")
	if err != nil {
		t.Fatal(err)
	}
	run = complete(t, s, run.ID)
	got := qualityReasons(t, s, run.ID)
	for _, reason := range []string{"conflicting_company_type", "conflicting_industry", "conflicting_products"} {
		if !containsString(got[bad], reason) {
			t.Fatalf("contradicting sourced facts must report %s: %v", reason, got[bad])
		}
	}
	if reasons, ok := got[good]; ok {
		t.Fatalf("agreeing sourced facts are not a conflict: %v", reasons)
	}
	if run.Quality != 1 {
		t.Fatalf("quality count: %d", run.Quality)
	}
	// The finding carries the existing evidence with its id, value, label and verdict.
	verdicts := map[int64]string{}
	for _, f := range findings(t, s, run.ID, "quality") {
		for _, m := range f.Members {
			if m.ID != bad {
				continue
			}
			raw, _ := json.Marshal(m.Summary["classification_evidence"])
			var checks []EvidenceCheck
			if err := json.Unmarshal(raw, &checks); err != nil {
				t.Fatal(err)
			}
			for _, c := range checks {
				verdicts[c.ID] = c.Label + "/" + c.Value + "/" + c.Verdict
			}
		}
	}
	want := map[int64]string{
		cafeID:   "fact/cafe/conflict",
		autoID:   "fact/Automotive manufacturing/conflict",
		dieselID: "fact/diesel engines/other_product",
		guessID:  "inference/Bakery/unsourced",
	}
	for id, v := range want {
		if verdicts[id] != v {
			t.Fatalf("evidence %d: want %s, got %q (%v)", id, v, verdicts[id], verdicts)
		}
	}
	// Nothing was overwritten: companies and evidence are unchanged.
	after, _ := db.GetAll(ctx, `SELECT id,data::text AS data,updated_at FROM okwhip_sourcing_evidence ORDER BY id`)
	companiesAfter, _ := db.GetAll(ctx, `SELECT id,data::text AS data,updated_at FROM okwhip_sourcing_companies ORDER BY id`)
	if before.Json() != after.Json() || companiesBefore.Json() != companiesAfter.Json() {
		t.Fatal("the audit changed a company or its evidence")
	}
}

// Review of df52868: evidence was read with LIMIT 100 and the cut was silent,
// so a conflict in the 101st row passed with quality=0. Every row is now
// evaluated; the finding shows at most 100, conflicts first, and says so.
func TestEveryClassificationEvidenceRowIsEvaluated(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	exec(t, db, `INSERT INTO okwhip_sourcing_strategies(id,name,config,created_at,updated_at) VALUES(1,'s','{}',1,1)`)
	exec(t, db, `INSERT INTO okwhip_sourcing_strategy_versions(strategy_id,version,name,status,config,created_at,updated_at)
 VALUES(1,1,'s','active','{"filters":{"countries":["US"],"company_types":["bakery"]}}',1,1)`)
	id := company(t, db, "Many Facts Bakery", "many.example", `{"country":"US","state":"CA","company_type":"bakery","industry":"Food service","products":["cream chargers"]}`)
	insert := func(field, value string) int64 {
		v, err := db.GetValue(ctx, `INSERT INTO okwhip_sourcing_evidence(company_id,data,created_at,updated_at) VALUES(?,jsonb_build_object('field',?::text,'value',?::text,'label','fact','kind','web_page','source_url','https://example.invalid/e','retrieved_at',5),1,1) RETURNING id`, id, field, value)
		if err != nil {
			t.Fatal(err)
		}
		return v.Int64()
	}
	insert("company_type", "bakery")
	insert("products", "cream chargers")
	for i := 0; i < 99; i++ {
		insert("industry", "Food service")
	}
	conflict := insert("industry", "Automotive manufacturing") // the 102nd row, beyond the old limit
	run, err := s.CreateRun(ctx, 1, Scope{Kinds: []string{KindCompany}}, "run-key-evidence-101")
	if err != nil {
		t.Fatal(err)
	}
	run = complete(t, s, run.ID)
	if run.Quality != 1 || !containsString(qualityReasons(t, s, run.ID)[id], "conflicting_industry") {
		t.Fatalf("a conflict beyond the first 100 rows was missed: quality=%d %v", run.Quality, qualityReasons(t, s, run.ID)[id])
	}
	for _, f := range findings(t, s, run.ID, "quality") {
		summary := f.Members[0].Summary
		raw, _ := json.Marshal(summary["classification_evidence"])
		var shown []EvidenceCheck
		_ = json.Unmarshal(raw, &shown)
		if len(shown) != 100 || summary["classification_evidence_total"] != float64(102) || summary["classification_evidence_truncated"] != true {
			t.Fatalf("display must be bounded and say it was cut: shown=%d total=%v truncated=%v", len(shown), summary["classification_evidence_total"], summary["classification_evidence_truncated"])
		}
		if shown[0].ID != conflict || shown[0].Verdict != "conflict" {
			t.Fatalf("the conflict must be shown first: %+v", shown[0])
		}
	}
}
