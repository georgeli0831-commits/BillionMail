package sourcingai

import (
	"billionmail-core/internal/service/okwhip/customerbatch"
	"context"
	"testing"
)

func TestPostgresRuntimeBatchCountsDistinguishPartialUnknownAndFailed(t *testing.T) {
	for _, tc := range []struct {
		name, output, resultStatus, errorCode string
		failed, unknown                       int
	}{
		{
			name: "usable-partial",
			output: outputJSON(
				modelFinding{Field: "products", Value: "whipped cream", Label: "fact", Quote: "We operate a bakery and use whipped cream.", SourceURL: "https://example.com/"},
				modelFinding{Field: "email", Value: "guessed@example.com", Label: "fact", Quote: "Email sales@example.com.", SourceURL: "https://example.com/"}),
			resultStatus: "partial", errorCode: modelOutputPartial,
		},
		{
			name: "no-usable-findings", output: outputJSON(modelFinding{Field: "products", Label: "unknown"}),
			resultStatus: "unknown", errorCode: modelNoUsableFindings, unknown: 1,
		},
		{
			name: "whole-output-rejected", output: outputJSON(modelFinding{Field: "products", Value: "invented", Label: "fact", Quote: "invented quotation", SourceURL: "https://example.com/"}),
			resultStatus: "failed", errorCode: "MODEL_OUTPUT_INVALID", failed: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newAIFixture(t)
			ctx := context.Background()
			f.store.modelCall = func(context.Context, modelConfig, modelRequest) (modelResponse, error) {
				f.modelCalls.Add(1)
				return modelResponse{Input: 100, Output: 100, Total: 200, Content: tc.output}, nil
			}
			input := f.input("research")
			input.URLs = []CompanyURLs{{CompanyID: f.company.Company.ID, URLs: []string{"https://example.com/"}}}
			run, err := f.store.Start(ctx, input, f.p, f.actor("batch-partial-integration"))
			if err != nil {
				t.Fatal(err)
			}
			f.startRuntime(t)
			done := f.wait(t, run.ID, "success", "partial", "failed")
			if done.Status != "partial" || done.ErrorCode != tc.errorCode || f.modelCalls.Load() != 1 {
				t.Fatal("runtime did not preserve partial status/code or one-call contract", done.Status, done.ErrorCode)
			}
			result, err := f.store.Result(ctx, run.ID, f.p)
			if err != nil || len(result.Companies) != 1 || result.Companies[0].Status != tc.resultStatus {
				t.Fatal("saved company outcome differs from runtime contract", err)
			}
			// Inspect before List refreshes: saveResult/finish must update the
			// ledger within their own transactions, including output warnings.
			row, err := f.db.GetOne(ctx, `SELECT status,result_count,failed_count,unknown_count,unprocessed_count,cancelled_count,counts_known FROM okwhip_customer_batches WHERE origin_kind='ai' AND origin_id=?`, run.ID)
			if err != nil || row["status"].String() != "partial" || row["result_count"].Int() != 1 || row["failed_count"].Int() != tc.failed || row["unknown_count"].Int() != tc.unknown || row["unprocessed_count"].Int() != 0 || row["cancelled_count"].Int() != 0 || !row["counts_known"].Bool() {
				t.Fatal("runtime ledger misclassified saved result", err, row)
			}
			page, err := customerbatch.List(ctx, f.db, customerbatch.ListInput{Family: "ai", Limit: 50})
			if err != nil || len(page.List) != 1 || !page.List[0].CountsKnown || page.List[0].Failed != tc.failed || page.List[0].Unknown != tc.unknown || page.List[0].Status != "partial" {
				t.Fatal("list sync changed authoritative outcome counts", err, page)
			}
			if f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 {
				t.Fatal("research integration created mail contacts")
			}
		})
	}
}
