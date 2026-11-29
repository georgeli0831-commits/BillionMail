package sourcing

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func TestPostgresImportPreviewCommitAndEvidence(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	strategy := createStrategy(t, s, "strategy-import")
	input := testImport()
	input.StrategyID = strategy.ID
	input.Rows = append(input.Rows, []string{"Synthetic Without Email", "synthetic.example.invalid", "", "forwarder"})
	actor := testActor("import-synthetic")
	actor.Source = "mcp_rows"
	preview, err := s.PreviewImport(ctx, input, actor)
	if err != nil || preview.Count != 2 || len(preview.Samples) != 2 || len(preview.DuplicateSuggestions) != 1 {
		t.Fatalf("preview: %#v %v", preview, err)
	}
	for _, table := range []string{"okwhip_sourcing_companies", "okwhip_sourcing_imports", "okwhip_sourcing_contacts", "bm_contacts"} {
		if count(t, s.DB, table) != 0 {
			t.Fatalf("preview wrote %s", table)
		}
	}
	result, err := s.CommitImport(ctx, input, actor)
	if err != nil || result.Count != 2 || len(result.CompanyIDs) != 2 || result.Source != "mcp_rows" || result.ClientDeclaredSHA256 != "" || result.CanonicalPayloadSHA256 != preview.CanonicalPayloadSHA256 {
		t.Fatalf("commit: %#v %v", result, err)
	}
	repeat, err := s.CommitImport(ctx, input, actor)
	if err != nil || repeat.BatchID != result.BatchID || count(t, s.DB, "okwhip_sourcing_imports") != 1 || count(t, s.DB, "okwhip_sourcing_companies") != 2 {
		t.Fatalf("idempotent import: %#v %v", repeat, err)
	}
	detail, err := s.GetCompany(ctx, result.CompanyIDs[0])
	if err != nil || len(detail.Contacts) != 1 || detail.Contacts[0].VerificationStatus != "none" || len(detail.Evidence) != 4 || len(detail.MergeSuggestions) != 1 {
		t.Fatalf("detail: %#v %v", detail, err)
	}
	for _, evidence := range detail.Evidence {
		if evidence.ImportBatchID != result.BatchID || evidence.ImportRow != 2 || evidence.RetrievedAt != input.RetrievedAt || evidence.Label != "fact" {
			t.Fatalf("lost evidence provenance: %#v", evidence)
		}
	}
	if len(detail.ImportBatches) != 1 || detail.ImportBatches[0].ID != result.BatchID || detail.ImportBatches[0].SourceName != input.SourceName || detail.ImportBatches[0].CanonicalPayloadSHA256 != result.CanonicalPayloadSHA256 || detail.ImportBatches[0].RowCount != 2 {
		t.Fatalf("batch provenance missing: %#v", detail.ImportBatches)
	}
	if count(t, s.DB, "bm_contacts") != 0 {
		t.Fatal("import activated original contacts")
	}
	if _, err := s.Approve(ctx, detail.Company.ID, detail.Company.Version, detail.Contacts[0].ID, true, testActor("unverified-approve")); !errors.Is(err, ErrApproval) {
		t.Fatalf("unverified email approved: %v", err)
	}
	second, err := s.GetCompany(ctx, result.CompanyIDs[1])
	if err != nil || len(second.Contacts) != 0 || second.Company.EntityRole != "forwarder" {
		t.Fatalf("company without email lost: %#v %v", second, err)
	}
	foreign := detail.Evidence[0].EvidenceInput
	foreign.ImportRow = 3
	if _, err := s.AddEvidence(ctx, detail.Company.ID, detail.Company.Version, foreign, testActor("foreign-row-evidence")); err == nil {
		t.Fatal("another company's import row accepted as provenance")
	}
	input.Rows[0][0] = "Changed"
	if _, err := s.CommitImport(ctx, input, actor); !errors.Is(err, ErrConflict) {
		t.Fatalf("same key different content: %v", err)
	}
}

func TestPostgresOwnerApprovalFrozenStrategyAndRollback(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	strategy := createStrategy(t, s, "strategy-approval")
	detail := createCandidate(t, s, strategy, "Synthetic buyer", "candidate-approval")
	detail = contactCandidate(t, s, detail, "owner@synthetic.example.invalid", "contact-approval")
	oldContact := detail.Contacts[0]
	config := strategy.Config
	config.GroupID = 2
	updated, err := s.UpdateStrategy(ctx, strategy.ID, strategy.Version, "Changed target", config, "active", testActor("strategy-version-two"))
	if err != nil || updated.Version != 2 {
		t.Fatalf("strategy update: %#v %v", updated, err)
	}
	historical, err := s.GetStrategy(ctx, strategy.ID, 1)
	if err != nil || historical.Config.GroupID != 1 || historical.Name != strategy.Name {
		t.Fatalf("immutable version: %#v %v", historical, err)
	}
	agent := testActor("not-owner-approval")
	agent.Owner, agent.Source = false, "mcp_rows"
	if _, err := s.Approve(ctx, detail.Company.ID, detail.Company.Version, oldContact.ID, true, agent); !errors.Is(err, ErrApproval) {
		t.Fatalf("agent approval: %v", err)
	}
	failing := testActor("approval-fault")
	failing.AfterTx = func(context.Context, gdb.TX, any) error { return errors.New("synthetic audit fault") }
	if _, err := s.Approve(ctx, detail.Company.ID, detail.Company.Version, oldContact.ID, true, failing); err == nil {
		t.Fatal("failed audit hook returned success")
	}
	if count(t, s.DB, "bm_contacts") != 0 || count(t, s.DB, "okwhip_sourcing_prospects") != 0 {
		t.Fatal("failed approval did not rollback contact/prospect")
	}
	unchanged, err := s.GetCompany(ctx, detail.Company.ID)
	if err != nil || unchanged.Company.Version != detail.Company.Version {
		t.Fatal("failed approval changed company version")
	}
	approved, err := s.Approve(ctx, detail.Company.ID, detail.Company.Version, oldContact.ID, true, testActor("approval-success"))
	if err != nil || approved.Company.Status != "approved" || approved.Company.ProspectID == 0 {
		t.Fatalf("approve: %#v %v", approved, err)
	}
	row, err := s.DB.GetOne(ctx, `SELECT group_id,active,status FROM bm_contacts`)
	if err != nil || row["group_id"].Int64() != 1 || row["active"].Int() != 1 || row["status"].Int() != 1 {
		t.Fatalf("approval used current instead of entered group: %#v %v", row, err)
	}
	if _, err := s.UpdateCompany(ctx, approved.Company.ID, approved.Company.Version, approved.Company.CompanyInput, testActor("approved-edit-refused")); err == nil {
		t.Fatal("approved prospect changed through candidate API")
	}
}

func TestPostgresImportFailureHasNoPartialRows(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	strategy := createStrategy(t, s, "strategy-rollback")
	input := testImport()
	input.StrategyID = strategy.ID
	actor := testActor("import-rollback")
	actor.Source = "mcp_rows"
	actor.AfterTx = func(context.Context, gdb.TX, any) error { return errors.New("synthetic audit failure") }
	if result, err := s.CommitImport(ctx, input, actor); err == nil || result.BatchID != 0 {
		t.Fatalf("fault gave success: %#v %v", result, err)
	}
	for _, table := range []string{"okwhip_sourcing_companies", "okwhip_sourcing_imports", "okwhip_sourcing_contacts", "okwhip_sourcing_evidence"} {
		if count(t, s.DB, table) != 0 {
			t.Fatalf("fault left %s", table)
		}
	}
	actor.AfterTx = nil
	input.Rows = append(input.Rows, []string{"", "", "", ""})
	if _, err := s.CommitImport(ctx, input, actor); err == nil || count(t, s.DB, "okwhip_sourcing_companies") != 0 {
		t.Fatalf("invalid last row partially imported: %v", err)
	}
	input.Rows = input.Rows[:1]
	if _, err := s.CommitImport(ctx, input, actor); err != nil {
		t.Fatal(err)
	}
	var replayed bool
	actor.AfterTx = func(context.Context, gdb.TX, any) error { replayed = true; return nil }
	if _, err := s.CommitImport(ctx, input, actor); err != nil || !replayed {
		t.Fatalf("idempotent replay skipped shared MCP transaction hook: %v", err)
	}
}

func TestPostgresEvidenceAndContactVersioning(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	strategy := createStrategy(t, s, "strategy-evidence")
	detail := createCandidate(t, s, strategy, "Synthetic evidence", "candidate-evidence")
	evidence := EvidenceInput{Field: "industry", Value: "foodservice", Kind: "web_page", SourceURL: "https://synthetic.example.invalid/about", RetrievedAt: time.Now().Unix(), Excerpt: "foodservice", Label: "fact"}
	added, err := s.AddEvidence(ctx, detail.Company.ID, detail.Company.Version, evidence, testActor("evidence-fact"))
	if err != nil || added.Company.Version != detail.Company.Version+1 || len(added.Evidence) != 1 {
		t.Fatalf("evidence add: %#v %v", added, err)
	}
	if _, err := s.AddEvidence(ctx, detail.Company.ID, detail.Company.Version, evidence, testActor("evidence-stale")); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale evidence version accepted: %v", err)
	}
	evidence.Label, evidence.BasisEvidenceIDs = "inference", []int64{added.Evidence[0].ID}
	inferred, err := s.AddEvidence(ctx, added.Company.ID, added.Company.Version, evidence, testActor("evidence-inference"))
	if err != nil || len(inferred.Evidence) != 2 {
		t.Fatalf("inference: %#v %v", inferred, err)
	}
	contact := testContact("public@synthetic.example.invalid")
	contact.VerificationStatus, contact.Checker, contact.CheckedAt = "none", "", 0
	withContact, err := s.AddContact(ctx, inferred.Company.ID, inferred.Company.Version, contact, testActor("contact-unverified"))
	if err != nil {
		t.Fatal(err)
	}
	verified, err := s.AddContact(ctx, withContact.Company.ID, withContact.Company.Version, testContact(contact.Email), testActor("contact-verified"))
	if err != nil || len(verified.Contacts) != 1 || verified.Contacts[0].ID != withContact.Contacts[0].ID || verified.Contacts[0].VerificationStatus != "valid" {
		t.Fatalf("contact verification upsert: %#v %v", verified, err)
	}
	excluded, err := s.ExcludeCompany(ctx, verified.Company.ID, verified.Company.Version, "Synthetic review exclusion", testActor("exclude-synthetic"))
	if err != nil || excluded.Company.Status != "excluded" {
		t.Fatalf("exclude: %#v %v", excluded, err)
	}
	if _, err := s.Approve(ctx, excluded.Company.ID, excluded.Company.Version, excluded.Contacts[0].ID, true, testActor("excluded-approve")); !errors.Is(err, ErrApproval) {
		t.Fatalf("excluded approved: %v", err)
	}
}
