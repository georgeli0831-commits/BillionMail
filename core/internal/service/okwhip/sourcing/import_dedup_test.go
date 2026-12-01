package sourcing

import (
	"billionmail-core/internal/service/okwhip/customerbatch"
	"context"
	"errors"
	"fmt"
	"github.com/gogf/gf/v2/database/gdb"
	"sync"
	"testing"
)

func TestPostgresImportConcurrentExactReusePreservesAllSources(t *testing.T) {
	s := fixture(t)
	strategy := createStrategy(t, s, "dedup-strategy")
	input := testImport()
	input.StrategyID = strategy.ID
	const total = 12
	results := make(chan ImportResult, total)
	errs := make(chan error, total)
	var wg sync.WaitGroup
	for i := 0; i < total; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			in := input
			in.SourceName = fmt.Sprintf("Synthetic source %d", i)
			actor := testActor(fmt.Sprintf("dedup-import-%d", i))
			actor.Source = "mcp_rows"
			r, e := s.CommitImport(context.Background(), in, actor)
			results <- r
			errs <- e
		}(i)
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var id int64
	created, reused := 0, 0
	for r := range results {
		if r.BatchName == "" || len(r.CompanyIDs) != 1 {
			t.Fatalf("missing batch metadata: %#v", r)
		}
		if id == 0 {
			id = r.CompanyIDs[0]
		}
		if id != r.CompanyIDs[0] {
			t.Fatal("concurrent import made a duplicate company")
		}
		created += r.NewCount
		reused += r.ReusedCount
	}
	if created != 1 || reused != total-1 || count(t, s.DB, "okwhip_sourcing_companies") != 1 || count(t, s.DB, "okwhip_sourcing_contacts") != 1 {
		t.Fatalf("created=%d reused=%d", created, reused)
	}
	detail, err := s.GetCompany(context.Background(), id)
	if err != nil || len(detail.ImportBatches) != total {
		t.Fatalf("lost sources: %d %v", len(detail.ImportBatches), err)
	}
	if count(t, s.DB, "okwhip_sourcing_import_members") != total || count(t, s.DB, "bm_contacts") != 0 || count(t, s.DB, "okwhip_sourcing_prospects") != 0 {
		t.Fatal("source loss or contact activation")
	}
	page, err := customerbatch.List(context.Background(), s.DB, customerbatch.ListInput{Family: "customs", Limit: 50})
	if err != nil || page.Total != total {
		t.Fatalf("ledger: %#v %v", page, err)
	}
	seen := map[int64]bool{}
	for _, b := range page.List {
		if seen[b.Sequence] {
			t.Fatal("duplicate daily sequence")
		}
		seen[b.Sequence] = true
	}
}

func TestPostgresImportReviewCrossStrategyCorrectionAndVerification(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	a := createStrategy(t, s, "dedup-strategy-a")
	b := createStrategy(t, s, "dedup-strategy-b")
	input := testImport()
	input.StrategyID = a.ID
	actor := testActor("dedup-first")
	actor.Source = "mcp_rows"
	first, err := s.CommitImport(ctx, input, actor)
	if err != nil {
		t.Fatal(err)
	}
	// Existing verification is stricter than the file and must survive a reimport.
	exec(t, s.DB, `UPDATE okwhip_sourcing_contacts SET data=jsonb_set(data,'{verification_status}','"valid"') WHERE company_id=?`, first.CompanyIDs[0])
	actor.IdempotencyKey = "dedup-verified"
	second, err := s.CommitImport(ctx, input, actor)
	if err != nil || second.ReusedCount != 1 {
		t.Fatalf("verification caused duplicate: %#v %v", second, err)
	}
	d, err := s.GetCompany(ctx, first.CompanyIDs[0])
	if err != nil || d.Contacts[0].VerificationStatus != "valid" {
		t.Fatal("import overwrote verification", err)
	}
	input.StrategyID = b.ID
	actor.IdempotencyKey = "dedup-cross-strategy"
	cross, err := s.CommitImport(ctx, input, actor)
	if err != nil || cross.NewCount != 1 || cross.ReviewCount != 1 || cross.ConflictCount != 1 || cross.CompanyIDs[0] == first.CompanyIDs[0] {
		t.Fatalf("cross strategy moved relation: %#v %v", cross, err)
	}
	input.StrategyID = a.ID
	input.Rows[0][0] = "Corrected different company"
	actor.IdempotencyKey = "dedup-conflict"
	conflict, err := s.CommitImport(ctx, input, actor)
	if err != nil || conflict.ReviewCount != 1 {
		t.Fatalf("conflict not review: %#v %v", conflict, err)
	}
	unchanged, _ := s.GetCompany(ctx, first.CompanyIDs[0])
	if unchanged.Company.Name != "Synthetic Bakery" {
		t.Fatal("overwrote company")
	}
}

func TestPostgresImportRollbackAlsoRollsBackLedgerNumber(t *testing.T) {
	s := fixture(t)
	strategy := createStrategy(t, s, "ledger-rollback-strategy")
	input := testImport()
	input.StrategyID = strategy.ID
	actor := testActor("ledger-rollback")
	actor.Source = "mcp_rows"
	actor.AfterTx = func(context.Context, gdb.TX, any) error { return errors.New("synthetic rollback") }
	if _, err := s.CommitImport(context.Background(), input, actor); err == nil {
		t.Fatal("audit rollback succeeded")
	}
	if count(t, s.DB, "okwhip_customer_batches") != 0 || count(t, s.DB, "okwhip_customer_batch_days") != 0 || count(t, s.DB, "okwhip_sourcing_import_members") != 0 || count(t, s.DB, "okwhip_sourcing_import_fact_keys") != 0 || count(t, s.DB, "okwhip_sourcing_import_evidence_sources") != 0 {
		t.Fatal("rollback left ledger or number")
	}
}

func TestPostgresDefaultCustomsStrategyIsExplicitAndIdempotent(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	// The shared fixture seeds explicit group IDs; advance only this isolated schema's sequence.
	exec(t, s.DB, `SELECT setval(pg_get_serial_sequence('bm_contact_groups','id'),(SELECT MAX(id) FROM bm_contact_groups))`)
	actor := testActor("default-customs")
	if _, err := s.EnsureCustomsStrategy(ctx, false, actor); !errors.Is(err, ErrApproval) {
		t.Fatal("missing confirmation accepted")
	}
	first, err := s.EnsureCustomsStrategy(ctx, true, actor)
	if err != nil {
		t.Fatal(err)
	}
	actor.IdempotencyKey = "default-customs-again"
	second, err := s.EnsureCustomsStrategy(ctx, true, actor)
	if err != nil || first.ID != second.ID || first.Config.GroupID == 1 || first.Config.GroupID == 2 {
		t.Fatalf("default not isolated/idempotent: %#v %v", second, err)
	}
	if count(t, s.DB, "bm_contacts") != 0 {
		t.Fatal("default activated contacts")
	}
}

func TestPostgresNameOnlyIsNotEnoughForCrossBatchReuse(t *testing.T) {
	s := fixture(t)
	strategy := createStrategy(t, s, "name-only-strategy")
	in := testImport()
	in.StrategyID = strategy.ID
	in.Columns = []string{"Company"}
	in.Mapping = map[string]int{"name": 0}
	in.Rows = [][]string{{"Synthetic common name"}, {"Synthetic common name"}}
	actor := testActor("name-only-first")
	actor.Source = "mcp_rows"
	first, err := s.CommitImport(context.Background(), in, actor)
	if err != nil || first.NewCount != 1 || first.ReusedCount != 1 {
		t.Fatalf("same-file duplicate not preserved as a technical duplicate: %#v %v", first, err)
	}
	in.Rows = in.Rows[:1]
	actor.IdempotencyKey = "name-only-second"
	second, err := s.CommitImport(context.Background(), in, actor)
	if err != nil || second.ReusedCount != 0 || second.NewCount != 1 || second.ReviewCount != 1 {
		t.Fatalf("name-only records auto-merged across batches: %#v %v", second, err)
	}
}

func TestPostgresImportDoesNotMoveBetweenStrategyVersions(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	strategy := createStrategy(t, s, "version-boundary-strategy")
	in := testImport()
	in.StrategyID = strategy.ID
	actor := testActor("version-one-import")
	actor.Source = "mcp_rows"
	first, err := s.CommitImport(ctx, in, actor)
	if err != nil {
		t.Fatal(err)
	}
	config := strategy.Config
	config.GroupID = 2
	updated, err := s.UpdateStrategy(ctx, strategy.ID, strategy.Version, strategy.Name, config, "active", testActor("version-two-strategy"))
	if err != nil {
		t.Fatal(err)
	}
	in.StrategyVersion = updated.Version
	actor.IdempotencyKey = "version-two-import"
	second, err := s.CommitImport(ctx, in, actor)
	if err != nil || second.NewCount != 1 || second.ReusedCount != 0 || second.ReviewCount != 1 || first.CompanyIDs[0] == second.CompanyIDs[0] {
		t.Fatalf("version/approval target moved: %#v %v", second, err)
	}
	original, err := s.GetCompany(ctx, first.CompanyIDs[0])
	if err != nil || original.Company.StrategyVersion != 1 {
		t.Fatal("old candidate version changed", err)
	}
}
