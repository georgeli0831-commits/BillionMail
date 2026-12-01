package sourcingai

import (
	"context"
	"strings"
	"testing"
)

func TestOutputDiagnosticPersistsWithoutReplyOrFindingAndKeepsUsageKnown(t *testing.T) {
	f := newAIFixture(t)
	const privateReply = "synthetic-private-unquoted-model-content"
	f.store.modelCall = func(context.Context, modelConfig, modelRequest) (modelResponse, error) {
		f.modelCalls.Add(1)
		return modelResponse{Input: 100, Output: 100, Total: 200, Content: outputJSON(modelFinding{
			Field: "products", Value: "whipped cream", Label: "fact", Quote: privateReply, SourceURL: "https://example.com/",
		})}, nil
	}
	run, err := f.store.Start(context.Background(), f.input("research"), f.p, f.actor("output-diagnostic-start"))
	if err != nil {
		t.Fatal(err)
	}
	f.startRuntime(t)
	done := f.wait(t, run.ID, "partial", "failed")
	if done.ErrorCode != "MODEL_OUTPUT_INVALID" || done.OutputErrorReason != OutputQuoteNotVerbatim || done.Budget.UsageUncertain || done.Budget.ReportedTotalTokens != 200 || f.modelCalls.Load() != 1 {
		t.Fatal("run lost diagnosis, known usage or one-call behavior")
	}
	result, err := f.store.Result(context.Background(), run.ID, f.p)
	if err != nil || len(result.Companies) != 1 || result.Companies[0].OutputErrorReason != OutputQuoteNotVerbatim || len(result.Companies[0].Findings) != 0 {
		t.Fatal("company diagnostic not persisted or invalid finding exposed")
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_evidence`) != 0 || f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 {
		t.Fatal("invalid model output changed evidence or mail contacts")
	}
	for _, statement := range []string{
		`SELECT data FROM okwhip_sourcing_ai_results WHERE run_id=?`,
		`SELECT data FROM okwhip_sourcing_ai_runs WHERE id=?`,
	} {
		row, err := f.db.GetOne(context.Background(), statement, run.ID)
		if err != nil || strings.Contains(row["data"].String(), privateReply) {
			t.Fatal("raw model reply entered result/run storage")
		}
	}
}
