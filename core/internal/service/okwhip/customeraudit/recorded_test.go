package customeraudit

// Medium ③ of the independent review: the filtered scope must reuse the D4
// conditions (country, company type including manual labels, industry,
// purchase products) with the search's own comparison, and must say which
// D4 conditions it does not reuse instead of widening silently.

import (
	"context"
	"errors"
	"testing"

	"billionmail-core/internal/service/okwhip/sourcingsearch"
)

func frozen(t *testing.T, s *Store, runID int64, kind string) map[int64]bool {
	t.Helper()
	rows, err := s.DB.GetAll(context.Background(), `SELECT entity_id FROM okwhip_customer_audit_scope WHERE run_id=? AND kind=?`, runID, kind)
	if err != nil {
		t.Fatal(err)
	}
	out := map[int64]bool{}
	for _, row := range rows {
		out[row["entity_id"].Int64()] = true
	}
	return out
}

func TestFilteredScopeReusesD4RecordedConditions(t *testing.T) {
	s, db := fixture(t)
	exec(t, db, `INSERT INTO okwhip_sourcing_strategies(id,name,config,created_at,updated_at) VALUES(1,'s','{}',1,1)`)
	ctx := context.Background()
	bakery := company(t, db, "Oven Co", "oven.example", `{"country":"US","company_type":"bakery","industry":"Food Service","products":["Whipped cream chargers"]}`)
	manual := company(t, db, "Pastry Hub", "pastry.example", `{"country":"us","company_type":"other_food","company_type_label":"Pastry  Supply","industry":"food service","products":["cream chargers, 8g"]}`)
	wrongCountry := company(t, db, "Maple Bake", "maple.example", `{"country":"CA","company_type":"bakery","industry":"Food Service","products":["cream chargers"]}`)
	noProducts := company(t, db, "Quiet Bake", "quiet.example", `{"country":"US","company_type":"bakery","industry":"Food Service"}`)
	substring := company(t, db, "Charge Co", "charge.example", `{"country":"US","company_type":"bakery","industry":"Food Service","products":["creamchargers"]}`)
	exec(t, db, `INSERT INTO okwhip_sourcing_contacts(company_id,email,data,created_at,updated_at) VALUES(?,'a@oven.example','{"email":"a@oven.example"}',1,1),(?,'b@maple.example','{"email":"b@maple.example"}',1,1)`, bakery, wrongCountry)

	recorded := &sourcingsearch.RecordedFilters{Countries: []string{"US"}, CompanyTypes: []string{"bakery"}, CompanyTypeLabels: []string{"pastry supply"},
		Industries: []string{"Food Service"}, Products: []string{"cream chargers"}}
	run, err := s.CreateRun(ctx, 1, Scope{Kinds: []string{KindCompany, KindCompanyContact, KindContact}, Recorded: recorded}, "run-key-d4-000000001")
	if err != nil {
		t.Fatal(err)
	}
	companies := frozen(t, s, run.ID, KindCompany)
	// Country and industry compare case-insensitively, the manual label by its
	// taxonomy key, products as a whole phrase: exactly the D4 search.
	if !companies[bakery] || !companies[manual] || companies[wrongCountry] || companies[noProducts] || companies[substring] || len(companies) != 2 {
		t.Fatalf("D4 conditions not reused: %v", companies)
	}
	// A missing field is not a match; it is counted, not silently included.
	if got := run.Snapshot[KindCompany].RecordedUnknown; got != 1 {
		t.Fatalf("companies left out for an unrecorded field: %d", got)
	}
	// Rows that belong to a company follow the same companies.
	if contacts := frozen(t, s, run.ID, KindCompanyContact); len(contacts) != 1 {
		t.Fatalf("company contacts: %v", contacts)
	}
	// Mailing-list contacts have no company: skipped and reported, never widened.
	if snap := run.Snapshot[KindContact]; snap.Applicable || snap.SkippedReason != "filter_not_applicable" {
		t.Fatalf("contact kind with D4 filters: %+v", snap)
	}
	if run.Full {
		t.Fatal("a D4-filtered run is not a full run")
	}

	// An edit after the snapshot that stops matching is drift, not a review.
	exec(t, db, `UPDATE okwhip_sourcing_companies SET data=jsonb_set(data,'{country}','"CA"') WHERE id=?`, manual)
	run = complete(t, s, run.ID)
	if run.Drifted != 1 || run.Error != "snapshot_drift" {
		t.Fatalf("drift after a D4 field edit: drifted=%d error=%q", run.Drifted, run.Error)
	}

	// Validation is the strategy's: unknown company type codes are refused.
	bad := &sourcingsearch.RecordedFilters{CompanyTypes: []string{"unknown"}}
	if _, err := s.CreateRun(ctx, 1, Scope{Kinds: []string{KindCompany}, Recorded: bad}, "run-key-d4-000000002"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid company type: %v", err)
	}
	// Empty conditions are no filter at all.
	empty, err := s.CreateRun(ctx, 1, Scope{Kinds: AllKinds, Recorded: &sourcingsearch.RecordedFilters{}}, "run-key-d4-000000003")
	if err == nil && (!empty.Full || empty.Scope.Recorded != nil) {
		t.Fatalf("empty D4 filters must not narrow: %+v", empty.Scope)
	}
}
