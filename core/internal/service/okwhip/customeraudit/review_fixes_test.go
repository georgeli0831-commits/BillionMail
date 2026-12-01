package customeraudit

// Regressions for the independent review of a753fef. Each test reproduces
// the reported failure and keeps the assertion that failed before the fix.

import (
	"context"
	"errors"
	"testing"
)

// ② Deactivated after the controller guard but before the Store transaction:
// nothing may commit.
func TestRevokedActorCommitsNothing(t *testing.T) {
	s, db := fixture(t)
	seed(t, db)
	ctx := context.Background()
	run, err := s.CreateRun(ctx, 1, Scope{Kinds: AllKinds}, "run-key-actor-000001")
	if err != nil {
		t.Fatal(err)
	}
	run = complete(t, s, run.ID)
	acme := byKey(findings(t, s, run.ID, "exact"), "company_exact")

	exec(t, db, `UPDATE account SET status=0 WHERE account_id=1`)
	runsBefore, _ := db.GetValue(ctx, `SELECT count(*) FROM okwhip_customer_audit_runs`)
	if _, err := s.CreateRun(ctx, 1, Scope{Kinds: []string{KindCompany}}, "run-key-actor-000002"); !errors.Is(err, ErrActor) {
		t.Fatalf("create by a deactivated admin: %v", err)
	}
	if runsAfter, _ := db.GetValue(ctx, `SELECT count(*) FROM okwhip_customer_audit_runs`); runsAfter.Int() != runsBefore.Int() {
		t.Fatal("a run was committed for a deactivated admin")
	}
	ids := memberIDs(acme.Members)
	if _, err := s.Decide(ctx, 1, Decision{FindingID: acme.ID, FindingVersion: acme.Version, Decision: "archive", CanonicalID: ids[0], ArchiveIDs: ids[1:], IdempotencyKey: "decide-actor-000000001"}); !errors.Is(err, ErrActor) {
		t.Fatalf("decide by a deactivated admin: %v", err)
	}
	if _, err := s.AutoClean(ctx, 1, run.ID, 50); !errors.Is(err, ErrActor) {
		t.Fatalf("auto-clean by a deactivated admin: %v", err)
	}
	if _, err := s.Cancel(ctx, 1, run.ID); !errors.Is(err, ErrActor) {
		t.Fatalf("cancel by a deactivated admin: %v", err)
	}
	if n, _ := db.GetValue(ctx, `SELECT count(*) FROM okwhip_customer_audit_actions`); n.Int() != 0 {
		t.Fatal("an action was committed for a deactivated admin")
	}
	// An active account without the admin role is refused too.
	exec(t, db, `UPDATE account SET status=1 WHERE account_id=1`)
	if _, err := s.Decide(ctx, 2, Decision{FindingID: acme.ID, FindingVersion: acme.Version, Decision: "dismiss", IdempotencyKey: "decide-actor-000000002"}); !errors.Is(err, ErrActor) {
		t.Fatalf("decide by a non-admin: %v", err)
	}
	// A role disabled after the guard is caught the same way.
	exec(t, db, `UPDATE role SET status=0 WHERE role_id=1`)
	if _, err := s.Step(ctx, 1, run.ID); !errors.Is(err, ErrActor) {
		t.Fatalf("step with a disabled admin role: %v", err)
	}
}

// ④ A contact added to the copy after the scan, with no company version bump,
// must make the finding stale instead of being archived.
func TestContactAddedAfterScanMakesArchiveStale(t *testing.T) {
	s, db := fixture(t)
	ids := seed(t, db)
	ctx := context.Background()
	run, err := s.CreateRun(ctx, 1, Scope{Kinds: []string{KindCompany}}, "run-key-related-00001")
	if err != nil {
		t.Fatal(err)
	}
	run = complete(t, s, run.ID)
	exec(t, db, `INSERT INTO okwhip_sourcing_contacts(company_id,email,data,created_at,updated_at) VALUES(?,'buyer@acme.example','{"email":"buyer@acme.example"}',300,300)`, ids["a2"])
	version, _ := db.GetValue(ctx, `SELECT version FROM okwhip_sourcing_companies WHERE id=?`, ids["a2"])
	if version.Int() != 1 {
		t.Fatal("fixture must not bump the company version")
	}
	result, err := s.AutoClean(ctx, 1, run.ID, 50)
	if err != nil || result.Archived != 0 || result.Stale != 1 {
		t.Fatalf("auto-clean must refuse the changed copy: %+v %v", result, err)
	}
	if n, _ := db.GetValue(ctx, `SELECT count(*) FROM okwhip_customer_audit_archive WHERE active`); n.Int() != 0 {
		t.Fatal("a company with a new contact was archived")
	}
	// Edited evidence is covered the same way.
	run2, err := s.CreateRun(ctx, 1, Scope{Kinds: []string{KindCompany}}, "run-key-related-00002")
	if err != nil {
		t.Fatal(err)
	}
	run2 = complete(t, s, run2.ID)
	f := byKey(findings(t, s, run2.ID, ""), "company_exact")
	if f != nil && f.Class == "exact" {
		t.Fatalf("copies with different contacts must not be exact: %+v", f)
	}
}

// ⑤ A single record with missing website, no evidence and a malformed email
// produces quality findings, not a clean "0 findings" run.
func TestSingleRecordQualityIssuesAreReported(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	exec(t, db, `INSERT INTO okwhip_sourcing_strategies(id,name,config,created_at,updated_at) VALUES(1,'s','{}',1,1)`)
	lonely := company(t, db, "Lonely Deli", "", `{}`)
	exec(t, db, `INSERT INTO okwhip_sourcing_contacts(company_id,email,data,created_at,updated_at) VALUES(?,'not-an-email','{"email":"not-an-email"}',1,1)`, lonely)
	exec(t, db, `INSERT INTO bm_contact_groups(id,name) VALUES(1,'g1')`)
	exec(t, db, `INSERT INTO bm_contacts(email,group_id) VALUES('bad@@x',1)`)
	run, err := s.CreateRun(ctx, 1, Scope{Kinds: AllKinds}, "run-key-quality-00001")
	if err != nil {
		t.Fatal(err)
	}
	run = complete(t, s, run.ID)
	quality := findings(t, s, run.ID, "quality")
	if run.Quality != 3 || len(quality) != 3 {
		t.Fatalf("expected three quality findings, got run.quality=%d list=%d", run.Quality, len(quality))
	}
	byKind := map[string][]string{}
	for _, f := range quality {
		byKind[f.Kind] = f.Reasons
	}
	for kind, reasons := range map[string][]string{
		KindCompany:        {"missing_website", "no_evidence"},
		KindCompanyContact: {"invalid_email", "missing_email_source"},
		KindContact:        {"invalid_email"},
	} {
		for _, reason := range reasons {
			if !containsString(byKind[kind], reason) {
				t.Fatalf("%s must report %s: %v", kind, reason, byKind[kind])
			}
		}
	}
	// Quality findings can only be dismissed, never archived or linked.
	f := quality[0]
	if _, err := s.Decide(ctx, 1, Decision{FindingID: f.ID, FindingVersion: f.Version, Decision: "link", CanonicalID: f.Members[0].ID, IdempotencyKey: "decide-quality-000001"}); !errors.Is(err, ErrRefused) {
		t.Fatalf("link on a quality finding: %v", err)
	}
	if _, err := s.Decide(ctx, 1, Decision{FindingID: f.ID, FindingVersion: f.Version, Decision: "dismiss", IdempotencyKey: "decide-quality-000002"}); err != nil {
		t.Fatalf("dismiss on a quality finding: %v", err)
	}
}

// ⑥ Combined class+status+kind filters return the matching findings.
func TestCombinedFindingFilters(t *testing.T) {
	s, db := fixture(t)
	seed(t, db)
	ctx := context.Background()
	run, err := s.CreateRun(ctx, 1, Scope{Kinds: AllKinds}, "run-key-filters-00001")
	if err != nil {
		t.Fatal(err)
	}
	run = complete(t, s, run.ID)
	for i := 0; i < 20; i++ { // map order used to vary between calls
		list, total, err := s.Findings(ctx, FindingQuery{RunID: run.ID, Class: "exact", Status: "open", Kind: KindCompany, Size: 100})
		if err != nil || total != 1 || len(list) != 1 || list[0].Kind != KindCompany || list[0].Class != "exact" {
			t.Fatalf("combined filter: total=%d list=%d %v", total, len(list), err)
		}
		_, total, err = s.Findings(ctx, FindingQuery{RunID: run.ID, Class: "review", Kind: KindCompany, Size: 100})
		if err != nil || total == 0 {
			t.Fatalf("class+kind filter: total=%d %v", total, err)
		}
	}
}

// ⑦ 55 identical copies: every copy is reported and archived, and Done is
// true only once nothing is left.
func TestLargeExactGroupIsNotCutAtFifty(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	exec(t, db, `INSERT INTO okwhip_sourcing_strategies(id,name,config,created_at,updated_at) VALUES(1,'s','{}',1,1)`)
	for i := 0; i < 55; i++ {
		company(t, db, "Same Foods", "same.example", `{"type":"bakery"}`)
	}
	run, err := s.CreateRun(ctx, 1, Scope{Kinds: []string{KindCompany}}, "run-key-large-0000001")
	if err != nil {
		t.Fatal(err)
	}
	run = complete(t, s, run.ID)
	exact := findings(t, s, run.ID, "exact")
	if run.Processed != 55 || run.Duplicates != 54 || len(exact) != 2 {
		t.Fatalf("processed=%d duplicates=%d findings=%d", run.Processed, run.Duplicates, len(exact))
	}
	for _, f := range exact {
		if f.Truncated {
			t.Fatal("no part may be truncated")
		}
	}
	first, err := s.AutoClean(ctx, 1, run.ID, 1)
	if err != nil || first.Done || first.Remaining != 1 || first.Archived != 49 {
		t.Fatalf("a page limit is not completion: %+v %v", first, err)
	}
	second, err := s.AutoClean(ctx, 1, run.ID, 1)
	if err != nil || !second.Done || second.Remaining != 0 || second.Archived != 5 {
		t.Fatalf("second page: %+v %v", second, err)
	}
	if n, _ := db.GetValue(ctx, `SELECT count(*) FROM okwhip_customer_audit_archive WHERE active`); n.Int() != 54 {
		t.Fatalf("archived %d of 54 copies", n.Int())
	}
}

// ⑧ A frozen candidate that becomes excluded before it is scanned is counted
// as drift, and the run says so.
func TestSnapshotDriftIsCountedHonestly(t *testing.T) {
	s, db := fixture(t)
	ids := seed(t, db)
	ctx := context.Background()
	exec(t, db, `UPDATE okwhip_sourcing_companies SET status='excluded',exclusion_reason='x' WHERE id NOT IN (?,?)`, ids["b1"], ids["c1"])
	run, err := s.CreateRun(ctx, 1, Scope{Kinds: []string{KindCompany}, CompanyStatus: "candidate"}, "run-key-drift-0000001")
	if err != nil || run.Total != 2 {
		t.Fatalf("snapshot total: %+v %v", run, err)
	}
	exec(t, db, `UPDATE okwhip_sourcing_companies SET status='excluded',exclusion_reason='later' WHERE id=?`, ids["c1"])
	company(t, db, "Late Candidate", "late.example", `{}`) // after the snapshot: not part of the run
	run = complete(t, s, run.ID)
	if run.Total != 2 || run.Processed != 2 || run.Drifted != 1 || run.Error != "snapshot_drift" {
		t.Fatalf("drift must be counted: total=%d processed=%d drifted=%d error=%q", run.Total, run.Processed, run.Drifted, run.Error)
	}
	// Deleting a frozen row is drift too.
	run2, err := s.CreateRun(ctx, 1, Scope{Kinds: []string{KindContact}}, "run-key-drift-0000002")
	if err != nil {
		t.Fatal(err)
	}
	exec(t, db, `DELETE FROM bm_contacts WHERE email='X@a.example'`)
	run2 = complete(t, s, run2.ID)
	if run2.Total != 3 || run2.Drifted != 1 || run2.Error != "snapshot_drift" {
		t.Fatalf("deleted row drift: %+v", run2)
	}
}
