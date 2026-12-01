package sourcingai

import (
	"context"
	"testing"
)

func TestPostgresPersistedFailedCompanyCountIsImmediate(t *testing.T) {
	f := newAIFixture(t)
	ctx := context.Background()
	run, err := f.store.Start(ctx, f.input("screen"), f.p, f.actor("batch-counts-start"))
	if err != nil {
		t.Fatal(err)
	}
	initial, err := f.db.GetOne(ctx, `SELECT unprocessed_count,counts_known FROM okwhip_customer_batches WHERE origin_kind='ai' AND origin_id=?`, run.ID)
	if err != nil || initial["unprocessed_count"].Int() != 1 || !initial["counts_known"].Bool() {
		t.Fatal("queued run did not record pending count", err, initial)
	}
	j, err := f.store.claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	result := CompanyResult{CompanyID: f.company.Company.ID, CompanyVersion: f.company.Company.Version, ResultVersion: f.company.Company.Version, Status: "failed", ErrorCode: "MODEL_OUTPUT_TRUNCATED"}
	if err := f.store.saveResult(ctx, j, result); err != nil {
		t.Fatal(err)
	}
	for _, finish := range []bool{false, true} {
		if finish {
			if err := f.store.finish(ctx, j, "partial", "MODEL_OUTPUT_TRUNCATED", ""); err != nil {
				t.Fatal(err)
			}
		}
		row, err := f.db.GetOne(ctx, `SELECT result_count,failed_count,unprocessed_count,counts_known FROM okwhip_customer_batches WHERE origin_kind='ai' AND origin_id=?`, run.ID)
		if err != nil || row["result_count"].Int() != 1 || row["failed_count"].Int() != 1 || row["unprocessed_count"].Int() != 0 || !row["counts_known"].Bool() {
			t.Fatal("persist/finish hid failed outcome", err, row)
		}
	}
}
