package sourcingai

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"errors"
	"github.com/gogf/gf/v2/database/gdb"
	"testing"
)

func TestResearchJobPersistsQuotedEvidenceAndUnverifiedContact(t *testing.T) {
	f := newAIFixture(t)
	ctx := context.Background()
	run, err := f.store.Start(ctx, f.input("research"), f.p, f.actor("ai-research-start"))
	if err != nil {
		t.Fatal(err)
	}
	again, err := f.store.Start(ctx, f.input("research"), f.p, f.actor("ai-research-start"))
	if err != nil || again.ID != run.ID {
		t.Fatal("start not idempotent")
	}
	f.startRuntime(t)
	done := f.wait(t, run.ID, "success", "partial", "failed")
	if done.Status != "success" || done.Completed != 1 || done.Budget.ModelCalls != 1 || done.Budget.HTTPRequests != 2 || done.Budget.ReportedTotalTokens != 200 {
		t.Fatalf("research job result: status%s code%s budget%+v", done.Status, done.ErrorCode, done.Budget)
	}
	result, err := f.store.Result(ctx, run.ID, f.p)
	if err != nil || len(result.Companies) != 1 || len(result.Companies[0].Findings) != 3 {
		t.Fatal("research results unavailable", err)
	}
	detail, err := sourcing.NewStore(f.db).GetCompany(ctx, f.company.Company.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Contacts) != 1 || detail.Contacts[0].VerificationStatus != "none" || detail.Contacts[0].EmailSourceURL != "https://example.com/" {
		t.Fatal("AI invented email verification")
	}
	if len(detail.Evidence) != 4 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_steps`) != 5 || f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 {
		t.Fatal("evidence/step atomic audit or no-send boundary")
	}
	for _, entry := range detail.Evidence {
		if entry.Label == "inference" && (len(entry.BasisEvidenceIDs) != 1 || entry.Excerpt == "") {
			t.Fatal("inference lacks same-company quote basis")
		}
	}
	if result.Companies[0].Screening.FoodFit.Value == nil || result.Companies[0].Screening.PurchaseSignal.Value == nil {
		t.Fatal("explainable scores missing")
	}
	f.store.loadModel = func(string, string) (modelConfig, error) { return modelConfig{}, ErrNotConfigured }
	if replay, err := f.store.Start(ctx, f.input("research"), f.p, f.actor("ai-research-start")); err != nil || replay.ID != run.ID {
		t.Fatal("model change broke idempotent acknowledgement")
	}
}

func TestStartAuditFailureAndMissingConfigurationWriteNothing(t *testing.T) {
	f := newAIFixture(t)
	ctx := context.Background()
	actor := f.actor("ai-audit-failure")
	actor.AfterTx = func(context.Context, gdb.TX, any) error { return errors.New("synthetic failure") }
	if _, err := f.store.Start(ctx, f.input("screen"), f.p, actor); err == nil {
		t.Fatal("audit failure accepted")
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_runs`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_audit`) != 0 {
		t.Fatal("audit failure partially committed")
	}
	f.store.loadModel = func(string, string) (modelConfig, error) { return modelConfig{}, ErrNotConfigured }
	if _, err := f.store.Start(ctx, f.input("research"), f.p, f.actor("ai-unconfigured-start")); !errors.Is(err, ErrNotConfigured) {
		t.Fatal("missing config not explicit", err)
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_runs`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_audit`) != 0 {
		t.Fatal("unconfigured start wrote a job")
	}
}

func TestCompanyVersionConflictDoesNotCallModelOrOverwrite(t *testing.T) {
	f := newAIFixture(t)
	ctx := context.Background()
	run, err := f.store.Start(ctx, f.input("research"), f.p, f.actor("ai-conflict-start"))
	if err != nil {
		t.Fatal(err)
	}
	input := f.company.Company.CompanyInput
	input.Name = "Owner edit after job start"
	if _, err := sourcing.NewStore(f.db).UpdateCompany(ctx, f.company.Company.ID, 1, input, f.actor("owner-concurrent-edit")); err != nil {
		t.Fatal(err)
	}
	f.startRuntime(t)
	done := f.wait(t, run.ID, "partial", "failed", "success")
	if done.ErrorCode != "VERSION_CONFLICT" || f.modelCalls.Load() != 0 || f.fetchCalls.Load() != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_evidence`) != 0 {
		t.Fatal("stale job overwrote or called providers")
	}
}

func TestScreenRulesOnlyAndCrashedJobNeverResumes(t *testing.T) {
	f := newAIFixture(t)
	ctx := context.Background()
	run, err := f.store.Start(ctx, f.input("screen"), f.p, f.actor("screen-rules-start"))
	if err != nil {
		t.Fatal(err)
	}
	runtime := f.startRuntime(t)
	done := f.wait(t, run.ID, "success")
	if done.ExecutionMode != "rules_only" || f.modelCalls.Load() != 0 || f.fetchCalls.Load() != 0 {
		t.Fatal("rules-only job pretended to use AI")
	}
	if runtime.Stop(ctx) != nil {
		t.Fatal("rules worker stop failed")
	}
	crashed, err := f.store.Start(ctx, f.input("screen"), f.p, f.actor("screen-crashed-start"))
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE okwhip_sourcing_ai_runs SET status='running',worker_id='dead-worker',lease_until=1 WHERE id=?`, crashed.ID)
	f.startRuntime(t)
	f.wait(t, crashed.ID, "interrupted")
	if f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_results WHERE run_id=?`, crashed.ID) != 0 {
		t.Fatal("crashed work silently resumed")
	}
}
