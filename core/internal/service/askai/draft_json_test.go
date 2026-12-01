package askai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func setupDraftModel(t *testing.T, name string) {
	t.Helper()
	if err := SetSupplierConfig(name, officialBase(name), "synthetic-draft-key"); err != nil {
		t.Fatal(err)
	}
	if err := SetSupplierStatus(name, true); err != nil {
		t.Fatal(err)
	}
	if err := AddModel(name, "Saved model", "saved-model", 4096, []string{"llm"}); err != nil {
		t.Fatal(err)
	}
}
func TestDraftJSONFourSavedModelsUseOneBoundedBrokerRequest(t *testing.T) {
	localAIFixture(t)
	calls := 0
	stubAIClient(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "POST" || !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			t.Fatal("unexpected network path", r.URL)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["stream"] != false || body["tools"] != nil || body["functions"] != nil {
			t.Fatal("unexpected tools/stream", body)
		}
		if r.URL.Host == "api.openai.com" {
			if body["max_completion_tokens"] != float64(4096) {
				t.Fatal(body)
			}
		} else if body["max_tokens"] != float64(4096) {
			t.Fatal(body)
		}
		if r.URL.Host == "api.deepseek.com" {
			thinking, _ := body["thinking"].(map[string]any)
			if thinking["type"] != "disabled" {
				t.Fatal("thinking not disabled")
			}
			format, _ := body["response_format"].(map[string]any)
			if format["type"] != "json_object" {
				t.Fatal("DeepSeek JSON output mode not requested")
			}
		}
		if r.URL.Host == "dashscope-intl.aliyuncs.com" && body["enable_thinking"] != false {
			t.Fatal("thinking not disabled")
		}
		if _, ok := r.Context().Deadline(); !ok {
			t.Fatal("missing deadline")
		}
		return aiResponse(200, `{"choices":[{"message":{"content":"{\"translations\":[]}"},"finish_reason":"stop"}]}`), nil
	})
	for _, name := range []string{"openai", "deepseek", "qwen", "claude"} {
		setupDraftModel(t, name)
		before := calls
		choices, err := DraftModelChoices()
		if err != nil || len(choices) == 0 || calls != before {
			t.Fatal(choices, err, calls)
		}
		public, _ := json.Marshal(choices)
		if strings.Contains(string(public), "synthetic-draft-key") {
			t.Fatal("key escaped")
		}
		value, err := GenerateDraftJSON(context.Background(), name, "saved-model", "translate data", `{"texts":[]}`)
		if err != nil || value != `{"translations":[]}` || calls != before+1 {
			t.Fatal(value, err, calls)
		}
	}
}
func TestDraftJSONFailureNeverRetriesOrReturnsCredential(t *testing.T) {
	localAIFixture(t)
	setupDraftModel(t, "deepseek")
	calls := 0
	for _, response := range []struct {
		status int
		body   string
	}{{401, `{"error":"synthetic-draft-key"}`}, {200, `{"choices":[{"message":{"content":"partial"},"finish_reason":"length"}]}`}, {200, `invalid`}} {
		stubAIClient(t, func(*http.Request) (*http.Response, error) {
			calls++
			return aiResponse(response.status, response.body), nil
		})
		before := calls
		value, err := GenerateDraftJSON(context.Background(), "deepseek", "saved-model", "translate", "data")
		if err == nil || value != "" || strings.Contains(err.Error(), "synthetic-draft-key") || calls != before+1 {
			t.Fatal(value, err, calls)
		}
	}
	if err := SetModelStatus("deepseek", "saved-model", false); err != nil {
		t.Fatal(err)
	}
	before := calls
	if _, err := GenerateDraftJSON(context.Background(), "deepseek", "saved-model", "translate", "data"); err == nil || calls != before {
		t.Fatal("disabled model invoked", err, calls)
	}
	choices, err := DraftModelChoices()
	if err != nil || len(choices) != 0 || calls != before {
		t.Fatal("disabled model selectable", choices, err, calls)
	}
}
