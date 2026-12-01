package sourcing

import (
	"billionmail-core/internal/service/okwhip/customerbatch"
	"context"
	"github.com/gogf/gf/v2/database/gdb"
	"testing"
	"time"
)

func TestPostgresAIBatchCountsSeparateFailuresUnknownAndUnprocessed(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	now := time.Now().Unix()
	exec(t, s.DB, `CREATE TABLE okwhip_sourcing_ai_runs(id TEXT PRIMARY KEY,status TEXT,data JSONB,created_at BIGINT)`)
	exec(t, s.DB, `CREATE TABLE okwhip_sourcing_ai_results(run_id TEXT,company_id BIGINT,data JSONB)`)
	for _, tc := range []struct {
		id, status, data                       string
		expectedUnprocessed, expectedCancelled int
	}{
		{"partial", "partial", `{"completed":3,"total":5}`, 2, 0},
		{"cancelled", "cancelled", `{"completed":3,"total":5}`, 0, 2},
	} {
		exec(t, s.DB, `INSERT INTO okwhip_sourcing_ai_runs VALUES(?,?,CAST(? AS JSONB),?)`, tc.id, tc.status, tc.data, now)
		exec(t, s.DB, `INSERT INTO okwhip_sourcing_ai_results VALUES(?,1,'{"status":"failed","error_code":"MODEL_OUTPUT_TRUNCATED"}'),(?,2,'{"status":"success","error_code":""}'),(?,3,'{"status":"unknown","error_code":""}')`, tc.id, tc.id, tc.id)
		if err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
			_, err := customerbatch.RegisterTx(tx, customerbatch.Input{Family: "ai", Provider: "synthetic", OriginKind: "ai", OriginID: tc.id, Operation: "research", Status: tc.status, StorageMode: "stored", CreatedAt: now})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		page, err := customerbatch.List(ctx, s.DB, customerbatch.ListInput{Family: "ai", Status: tc.status, Limit: 50})
		if err != nil || len(page.List) != 1 {
			t.Fatal(err, page)
		}
		b := page.List[0]
		if !b.CountsKnown || b.Results != 3 || b.Failed != 1 || b.Unknown != 1 || b.Unprocessed != tc.expectedUnprocessed || b.Cancelled != tc.expectedCancelled {
			t.Fatalf("outcome categories incorrect: %#v", b)
		}
	}
	// Missing run counters cannot be promoted to known zero/pending counts.
	exec(t, s.DB, `UPDATE okwhip_sourcing_ai_runs SET data='{}'::jsonb WHERE id='partial'`)
	page, err := customerbatch.List(ctx, s.DB, customerbatch.ListInput{Family: "ai", Status: "partial", Limit: 50})
	if err != nil || len(page.List) != 1 || page.List[0].CountsKnown || page.List[0].Unprocessed != 2 {
		t.Fatal("missing counters invented zero", err, page)
	}
}

func TestPostgresAIBatchMissingResultsRemainUnknown(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	now := time.Now().Unix()
	exec(t, s.DB, `CREATE TABLE okwhip_sourcing_ai_runs(id TEXT PRIMARY KEY,status TEXT,data JSONB,created_at BIGINT)`)
	exec(t, s.DB, `INSERT INTO okwhip_sourcing_ai_runs VALUES('missing-results','success','{"completed":2,"total":2}',?)`, now)
	if err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		_, err := customerbatch.RegisterTx(tx, customerbatch.Input{Family: "ai", Provider: "synthetic", OriginKind: "ai", OriginID: "missing-results", Operation: "research", Status: "success", StorageMode: "stored", CreatedAt: now})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	exec(t, s.DB, `UPDATE okwhip_customer_batches SET result_count=7,failed_count=3 WHERE origin_kind='ai'`)
	page, err := customerbatch.List(ctx, s.DB, customerbatch.ListInput{Family: "ai", Status: "success", Limit: 50})
	if err != nil || len(page.List) != 1 || page.List[0].CountsKnown || page.List[0].Results != 7 || page.List[0].Failed != 3 {
		t.Fatal("missing results replaced with guessed zeros", err, page)
	}
}

func TestPostgresAIBatchCountsKeepUsablePartialSeparateFromFailure(t *testing.T) {
	s := fixture(t)
	ctx := context.Background()
	now := time.Now().Unix()
	exec(t, s.DB, `CREATE TABLE okwhip_sourcing_ai_runs(id TEXT PRIMARY KEY,status TEXT,data JSONB,created_at BIGINT)`)
	exec(t, s.DB, `CREATE TABLE okwhip_sourcing_ai_results(run_id TEXT,company_id BIGINT,data JSONB)`)
	exec(t, s.DB, `INSERT INTO okwhip_sourcing_ai_runs VALUES('mixed-partial','partial','{"completed":8,"total":10}',?)`, now)
	exec(t, s.DB, `INSERT INTO okwhip_sourcing_ai_results VALUES
	 ('mixed-partial',1,'{"status":"success","error_code":""}'),
	 ('mixed-partial',2,'{"status":"partial","error_code":"MODEL_OUTPUT_PARTIAL","findings":[{"field":"products","label":"fact","value":"whipped cream"}]}'),
	 ('mixed-partial',3,'{"status":"unknown","error_code":"MODEL_NO_USABLE_FINDINGS"}'),
	 ('mixed-partial',4,'{"status":"failed","error_code":"MODEL_OUTPUT_INVALID"}'),
	 ('mixed-partial',5,'{"status":"partial","error_code":"MODEL_OUTPUT_TRUNCATED"}'),
	 ('mixed-partial',6,'{"status":"partial","error_code":""}'),
	 ('mixed-partial',7,'{"status":"rules_only","error_code":""}'),
	 ('mixed-partial',8,'{"status":"partial","error_code":"MODEL_NO_USABLE_FINDINGS"}')`)
	if err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		_, err := customerbatch.RegisterTx(tx, customerbatch.Input{Family: "ai", Provider: "synthetic", OriginKind: "ai", OriginID: "mixed-partial", Operation: "research", Status: "partial", StorageMode: "stored", CreatedAt: now})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, cancelled := range []bool{false, true} {
		if cancelled {
			exec(t, s.DB, `UPDATE okwhip_sourcing_ai_runs SET status='cancelled' WHERE id='mixed-partial'`)
		}
		page, err := customerbatch.List(ctx, s.DB, customerbatch.ListInput{Family: "ai", Limit: 50})
		if err != nil || len(page.List) != 1 {
			t.Fatal(err, page)
		}
		b := page.List[0]
		pending, stopped := 2, 0
		if cancelled {
			pending, stopped = 0, 2
		}
		if !b.CountsKnown || b.Results != 8 || b.Failed != 2 || b.Unknown != 3 || b.Unprocessed != pending || b.Cancelled != stopped {
			t.Fatalf("usable partial/no-usable outcome or remaining counts misclassified: %#v", b)
		}
	}
}
