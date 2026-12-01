package customeraudit

// Independent review of ea17684, budget P2: provider usage is untrusted.
// Missing, partial, negative, inconsistent or implausible usage keeps the
// whole reservation as uncertain; it is never released and never makes the
// used total go negative or shrink. Nothing is retried.

import (
	"math"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestUntrustedUsageKeepsTheReservation(t *testing.T) {
	cases := []struct {
		name    string
		usage   interface{}
		trusted bool
	}{
		{"honest", map[string]int64{"prompt_tokens": 100, "completion_tokens": 20, "total_tokens": 120}, true},
		{"honest without total", map[string]int64{"prompt_tokens": 100, "completion_tokens": 20}, true},
		{"negative prompt", map[string]int64{"prompt_tokens": -1000000, "completion_tokens": 20}, false},
		{"completion only", map[string]int64{"completion_tokens": 20}, false},
		{"prompt only", map[string]int64{"prompt_tokens": 100}, false},
		{"total disagrees", map[string]int64{"prompt_tokens": 100, "completion_tokens": 20, "total_tokens": 20}, false},
		{"over the output cap", map[string]int64{"prompt_tokens": 100, "completion_tokens": aiMaxOutput + 1}, false},
		{"beyond the reservation", map[string]int64{"prompt_tokens": 9000000, "completion_tokens": 20}, false},
		{"zero", map[string]int64{"prompt_tokens": 0, "completion_tokens": 0}, false},
		{"absent", nil, false},
		// Review of df52868: the sum used to be computed first and wrapped.
		{"overflowing sum", map[string]int64{"prompt_tokens": math.MaxInt64, "completion_tokens": 20, "total_tokens": math.MinInt64 + 19}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, db := fixture(t)
			seed(t, db)
			ctx := context.Background()
			run, _ := s.CreateRun(ctx, 1, Scope{Kinds: AllKinds}, "run-key-usage-0000001")
			run = complete(t, s, run.ID)
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				body := map[string]interface{}{"choices": []map[string]interface{}{{"index": 0, "finish_reason": "stop",
					"message": map[string]string{"role": "assistant", "content": `{"decision":"needs_review","confidence":0.4,"reasons":[]}`}}}}
				if c.usage != nil {
					body["usage"] = c.usage
				}
				raw, _ := json.Marshal(body)
				w.Write(raw)
			}))
			t.Cleanup(server.Close)
			oldLoad, oldClient := loadModel, newModelClient
			loadModel = func(supplier, model string) (modelConfig, error) {
				return modelConfig{Supplier: "deepseek", Model: model, Key: "synthetic", BaseURL: server.URL}, nil
			}
			newModelClient = func(string) (*http.Client, error) { return server.Client(), nil }
			t.Cleanup(func() { loadModel, newModelClient = oldLoad, oldClient })

			got, err := s.Suggest(ctx, 1, AIRequest{RunID: run.ID, Supplier: "deepseek", Model: "m", Limit: 1})
			if err != nil || calls.Load() != 1 {
				t.Fatalf("one call: %+v %v calls=%d", got, err, calls.Load())
			}
			b := got.Budget
			if b.ReservedCalls != 0 || b.ReservedTokens != 0 || b.UsedCalls != 1 {
				t.Fatalf("reservation must settle exactly once: %+v", b)
			}
			row, _ := db.GetOne(ctx, `SELECT ai_input_tokens,ai_output_tokens,ai_uncertain_tokens FROM okwhip_customer_audit_runs WHERE id=?`, run.ID)
			if row["ai_input_tokens"].Int64() < 0 || row["ai_output_tokens"].Int64() < 0 || b.UsedTokens <= 0 {
				t.Fatalf("used tokens went negative: %+v %v", b, row.Map())
			}
			if c.trusted {
				if b.Uncertain != 0 || b.UsedTokens != 120 {
					t.Fatalf("honest usage settles to the report: %+v", b)
				}
				return
			}
			if b.Uncertain != 1 || row["ai_input_tokens"].Int64() != 0 || row["ai_output_tokens"].Int64() != 0 || b.UsedTokens != row["ai_uncertain_tokens"].Int64() || b.UsedTokens <= 120 {
				t.Fatalf("untrusted usage must keep the full reservation as uncertain: %+v %v", b, row.Map())
			}
			// Not retried automatically: exactly one call, the finding is settled
			// (not left running, not reset to be asked again).
			if n, _ := db.GetValue(ctx, `SELECT count(*) FROM okwhip_customer_audit_findings WHERE run_id=? AND ai_status IN ('suggested','failed')`, run.ID); n.Int() != 1 || calls.Load() != 1 {
				t.Fatalf("settled findings=%d calls=%d", n.Int(), calls.Load())
			}
		})
	}
}

// The parts are bounded before they are added, so no provider value can wrap
// the sum into the reservation.
func TestTrustedUsageCannotOverflow(t *testing.T) {
	for _, usage := range []string{
		`{"usage":{"prompt_tokens":9223372036854775807,"completion_tokens":20}}`,
		`{"usage":{"prompt_tokens":9223372036854775807,"completion_tokens":20,"total_tokens":-9223372036854775789}}`,
		`{"usage":{"prompt_tokens":20,"completion_tokens":9223372036854775807}}`,
		`{"usage":{"prompt_tokens":9223372036854775807,"completion_tokens":9223372036854775807,"total_tokens":-2}}`,
	} {
		if got := trustedUsage([]byte(usage), 5000); got.Known {
			t.Fatalf("overflowing usage trusted: %s -> %+v", usage, got)
		}
	}
	if got := trustedUsage([]byte(`{"usage":{"prompt_tokens":4000,"completion_tokens":1000,"total_tokens":5000}}`), 5000); !got.Known {
		t.Fatal("usage exactly at the reservation must settle")
	}
}
