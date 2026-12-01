package customeraudit

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// A run has one AI budget for all its calls. Each call is reserved before it
// is sent; when the next call does not fit the run pauses, and raising the
// budget resumes it. A call without reported usage keeps its reservation.
func TestWholeRunAIBudgetReservesPausesAndResumes(t *testing.T) {
	s, db := fixture(t)
	seed(t, db)
	ctx := context.Background()
	run, _ := s.CreateRun(ctx, 1, Scope{Kinds: AllKinds}, "run-key-budget-000001")
	run = complete(t, s, run.ID)
	if run.AIBudget.Calls != defaultAIBudgetCalls || run.AIBudget.Tokens != defaultAIBudgetTokens {
		t.Fatalf("default budget: %+v", run.AIBudget)
	}
	open := run.Conflicts + run.Reviews
	if open < 3 {
		t.Fatalf("fixture needs at least three AI-eligible findings, has %d", open)
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		usage := map[string]int{"prompt_tokens": 100, "completion_tokens": 20, "total_tokens": 120}
		if n == 3 {
			usage = nil // the provider did not report usage
		}
		resp, _ := json.Marshal(map[string]interface{}{"choices": []map[string]interface{}{{"index": 0, "finish_reason": "stop",
			"message": map[string]string{"role": "assistant", "content": `{"decision":"needs_review","confidence":0.4,"reasons":[]}`}}}, "usage": usage})
		w.Write(resp)
	}))
	t.Cleanup(server.Close)
	oldLoad, oldClient := loadModel, newModelClient
	loadModel = func(supplier, model string) (modelConfig, error) {
		return modelConfig{Supplier: "deepseek", Model: model, Key: "synthetic", BaseURL: server.URL}, nil
	}
	newModelClient = func(string) (*http.Client, error) { return server.Client(), nil }
	t.Cleanup(func() { loadModel, newModelClient = oldLoad, oldClient })

	if _, err := s.SetAIBudget(ctx, 1, run.ID, 2, defaultAIBudgetTokens); err != nil {
		t.Fatal(err)
	}
	first, err := s.Suggest(ctx, 1, AIRequest{RunID: run.ID, Supplier: "deepseek", Model: "m", Limit: 10})
	if err != nil || calls.Load() != 2 || !first.Paused || first.Budget.UsedCalls != 2 || first.Budget.ReservedCalls != 0 || first.Budget.UsedTokens != 240 {
		t.Fatalf("first call batch must stop at the budget: %+v %v calls=%d", first, err, calls.Load())
	}
	again, err := s.Suggest(ctx, 1, AIRequest{RunID: run.ID, Supplier: "deepseek", Model: "m", Limit: 10})
	if err != nil || calls.Load() != 2 || !again.Paused {
		t.Fatalf("a paused run must not call: %+v %v", again, err)
	}
	if _, err := s.SetAIBudget(ctx, 1, run.ID, 1, defaultAIBudgetTokens); !errors.Is(err, ErrBudget) {
		t.Fatalf("budget below used must be refused: %v", err)
	}
	resumed, err := s.SetAIBudget(ctx, 1, run.ID, 3, defaultAIBudgetTokens)
	if err != nil || resumed.Paused {
		t.Fatalf("raising the budget resumes: %+v %v", resumed, err)
	}
	third, err := s.Suggest(ctx, 1, AIRequest{RunID: run.ID, Supplier: "deepseek", Model: "m", Limit: 10})
	if err != nil || calls.Load() != 3 || third.Budget.UsedCalls != 3 || third.Budget.Uncertain != 1 || third.Budget.UsedTokens <= 240 {
		t.Fatalf("call without usage keeps its reservation: %+v %v", third, err)
	}
	// A token budget smaller than one reservation pauses before any call.
	run2Tokens := third.Budget.UsedTokens + 10
	if _, err := s.SetAIBudget(ctx, 1, run.ID, 50, run2Tokens); err != nil {
		t.Fatal(err)
	}
	if tight, err := s.Suggest(ctx, 1, AIRequest{RunID: run.ID, Supplier: "deepseek", Model: "m", Limit: 10}); err != nil || !tight.Paused || calls.Load() != 3 {
		t.Fatalf("token budget must be reserved before the call: %+v %v", tight, err)
	}
	if n, _ := db.GetValue(ctx, `SELECT count(*) FROM okwhip_customer_audit_findings WHERE ai_status='running'`); n.Int() != 0 {
		t.Fatal("no finding may stay claimed after a pause")
	}
}
