package sourcing

import (
	"billionmail-core/internal/service/okwhip/customerbatch"
	"context"
	"fmt"
	"github.com/gogf/gf/v2/database/gdb"
	"sync"
	"testing"
	"time"
)

func TestPostgresBatchSingaporeConcurrentOriginsReplayAndRollover(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 15, 59, 59, 0, time.UTC).Unix()
	var wg sync.WaitGroup
	errs := make(chan error, 30)
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs <- s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
				family, provider := "ai", "synthetic-model"
				if (i%15)%2 == 0 {
					family, provider = "search_engine", "brave"
				}
				_, err := customerbatch.RegisterTx(tx, customerbatch.Input{Family: family, Provider: provider, Operation: "synthetic", OriginKind: "synthetic", OriginID: fmt.Sprintf("origin-%d", i%15), Status: "completed", StorageMode: "ephemeral", CreatedAt: now})
				return err
			})
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if count(t, s.DB, "okwhip_customer_batches") != 15 {
		t.Fatal("replay created an extra batch")
	}
	row, err := s.DB.GetOne(ctx, `SELECT MIN(daily_sequence) AS first,MAX(daily_sequence) AS last,COUNT(DISTINCT daily_sequence) AS numbers,MIN(batch_date) AS day FROM okwhip_customer_batches`)
	if err != nil || row["first"].Int() != 1 || row["last"].Int() != 15 || row["numbers"].Int() != 15 || row["day"].String() != "2026-12-01" {
		t.Fatal("not an atomic Singapore counter", err)
	}
	var next customerbatch.Batch
	err = s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		var e error
		next, e = customerbatch.RegisterTx(tx, customerbatch.Input{Family: "manual", Operation: "synthetic", OriginKind: "synthetic", OriginID: "next-day", Status: "completed", StorageMode: "stored", CreatedAt: now + 1})
		return e
	})
	if err != nil || next.Date != "2026-12-02" || next.Sequence != 1 {
		t.Fatalf("UTC midnight used instead of Singapore: %#v %v", next, err)
	}
	exec(t, s.DB, `UPDATE okwhip_customer_batch_days SET sequence=999 WHERE id='2026-12-02'`)
	err = s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		var e error
		next, e = customerbatch.RegisterTx(tx, customerbatch.Input{Family: "manual", Operation: "synthetic", OriginKind: "synthetic", OriginID: "above-999", Status: "completed", StorageMode: "stored", CreatedAt: now + 2})
		return e
	})
	if err != nil || next.Sequence != 1000 {
		t.Fatal("counter wrapped at 999", err, next.Sequence)
	}
}

func TestPostgresImportReusedChannelRowsStayCompanyOwned(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	strategy := createStrategy(t, s, "channel-reuse-strategy")
	input := channelImport()
	input.Mapping["domain"] = len(input.Columns)
	input.Columns = append(input.Columns, "Domain")
	input.Mapping["country"] = len(input.Columns)
	input.Columns = append(input.Columns, "Country")
	input.Rows[0] = append(input.Rows[0], "synthetic.example.invalid", "US")
	input.StrategyID = strategy.ID
	first, err := s.CommitImport(ctx, input, channelImportActor("channel-reuse-first"))
	if err != nil {
		t.Fatal(err)
	}
	input.SourceName = "Synthetic second channel source"
	second, err := s.CommitImport(ctx, input, channelImportActor("channel-reuse-second"))
	if err != nil || second.ReusedCount != 1 || first.CompanyIDs[0] != second.CompanyIDs[0] {
		t.Fatal("channel import not reused", err)
	}
	detail, err := s.GetCompany(ctx, first.CompanyIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	err = s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		batches, valid, e := ImportReferencesTx(tx, detail.Company.ID, detail.Evidence)
		if e != nil {
			return e
		}
		if len(batches) != 2 || !valid[ImportEvidenceReferenceKey(detail.Evidence[0].ID, first.BatchID, 2)] || !valid[ImportEvidenceReferenceKey(detail.Evidence[0].ID, second.BatchID, 2)] || valid[ImportEvidenceReferenceKey(detail.Evidence[0].ID, second.BatchID, 3)] {
			t.Error("lost later batch or accepted unrelated source row")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPostgresBatchBackfillPreservesFailureAndReadsDoNotCreate(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	exec(t, s.DB, `CREATE TABLE okwhip_sourcing_ai_runs(id TEXT PRIMARY KEY,status TEXT,data JSONB,created_at BIGINT)`)
	original := time.Date(2026, 11, 30, 2, 0, 0, 0, time.UTC).Unix()
	exec(t, s.DB, `INSERT INTO okwhip_sourcing_ai_runs VALUES('synthetic-old-run','partial','{"supplier_name":"synthetic","model_id":"test-model","strategy_id":1,"mode":"research","completed":1,"total":20,"error_code":"SYNTHETIC_FAILURE"}',?)`, original)
	page, err := customerbatch.List(ctx, s.DB, customerbatch.ListInput{Limit: 50})
	if err != nil || page.Total != 0 {
		t.Fatal("read created historical batch", err)
	}
	for repeat := 0; repeat < 2; repeat++ {
		if err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error { return customerbatch.BackfillTx(tx) }); err != nil {
			t.Fatal(err)
		}
	}
	page, err = customerbatch.List(ctx, s.DB, customerbatch.ListInput{Limit: 50})
	if err != nil || page.Total != 1 || page.List[0].Status != "partial" || page.List[0].CreatedAt != original || page.List[0].Date != "2026-11-30" || page.List[0].CountsKnown {
		t.Fatalf("backfill rewrote original state or invented known counts: %#v %v", page, err)
	}
	if count(t, s.DB, "okwhip_customer_batches") != 1 {
		t.Fatal("backfill/read replay consumed more batches")
	}
}
