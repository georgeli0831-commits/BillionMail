package sourcingai

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingweb"
)

func TestResearchOutputUsesSavedLimitWithinHardBudget(t *testing.T) {
	page := sourcingweb.Page{SourceURL: "https://example.com/", Text: "Foodservice wholesale supplies"}
	for _, limit := range []int{512, 2048, 4096, 8192} {
		request, _, err := fitPrompt(modelConfig{MaxOutput: limit}, "Example", []sourcingweb.Page{page}, Budget{MaxTokens: 20000})
		want := limit
		if want > researchMaxOutput {
			want = researchMaxOutput
		}
		raw, _ := json.Marshal(request.Messages)
		if err != nil || request.MaxOutput != want || len(raw)+request.MaxOutput+1024 > 20000 {
			t.Fatal("saved output limit or conservative budget changed", limit, err)
		}
	}
}

func TestKnownTruncationIsCompanyFailureAndBatchContinuesWithoutRetry(t *testing.T) {
	f := newAIFixture(t)
	ctx := context.Background()
	second, err := sourcing.NewStore(f.db).CreateCompany(ctx, f.strategy.ID, 1, sourcing.CompanyInput{Name: "Second Bakery", Domain: "second.example.com", EntityRole: "buyer", CompanyType: "unknown"}, f.actor("second-create"))
	if err != nil {
		t.Fatal(err)
	}
	input := f.input("research")
	input.CompanyIDs = append(input.CompanyIDs, second.Company.ID)
	original := f.store.modelCall
	calls := 0
	f.store.modelCall = func(ctx context.Context, config modelConfig, request modelRequest) (modelResponse, error) {
		calls++
		if calls == 1 {
			return modelResponse{Input: 100, Output: request.MaxOutput, Total: 100 + request.MaxOutput}, ErrOutputTruncated
		}
		response, err := original(ctx, config, request)
		response.Content = strings.ReplaceAll(response.Content, "https://example.com/", "https://second.example.com/")
		return response, err
	}
	run, err := f.store.Start(ctx, input, f.p, f.actor("known-truncation-start"))
	if err != nil {
		t.Fatal(err)
	}
	f.startRuntime(t)
	done := f.wait(t, run.ID, "success", "partial", "failed")
	if calls < 2 || done.Budget.UsageUncertain || done.Completed != 2 {
		t.Fatal("known usage interrupted unrelated company", calls, done)
	}
	result, err := f.store.Result(ctx, run.ID, f.p)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Companies) != 2 || result.Companies[0].ErrorCode != "MODEL_OUTPUT_TRUNCATED" || len(result.Companies[0].Findings) != 0 {
		t.Fatal("truncated finding accepted or error hidden", result)
	}
	if calls != 2 || len(result.Companies[1].Findings) == 0 {
		t.Fatal("next company was not successfully processed exactly once", result)
	}
	if calls != done.Budget.ModelCalls || f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 {
		t.Fatal("unreserved retry or message/contact side effect")
	}
}

func TestMissingUsageStillWinsOverKnownContentError(t *testing.T) {
	f := newAIFixture(t)
	f.store.modelCall = func(context.Context, modelConfig, modelRequest) (modelResponse, error) {
		return modelResponse{}, ErrOutputTruncated
	}
	run, err := f.store.Start(context.Background(), f.input("research"), f.p, f.actor("truncation-missing-usage"))
	if err != nil {
		t.Fatal(err)
	}
	f.startRuntime(t)
	done := f.wait(t, run.ID, "partial", "failed")
	if !done.Budget.UsageUncertain || done.ErrorCode != "USAGE_UNCERTAIN" || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_evidence`) != 0 {
		t.Fatal("missing usage protection weakened", done)
	}
}
