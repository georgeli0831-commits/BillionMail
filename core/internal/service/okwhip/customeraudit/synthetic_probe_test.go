package customeraudit

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type syntheticTransport func(*http.Request) (*http.Response, error)

func (f syntheticTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSyntheticDuplicateProbe(t *testing.T) {
	model := modelConfig{"deepseek", "example", "synthetic-key", "https://example.invalid/v1"}
	for _, failure := range []string{"", "status", "usage", "evidence", "decision", "malformed"} {
		calls := 0
		client := &http.Client{Transport: syntheticTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			var body struct {
				Model    string `json:"model"`
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
				Tools    any               `json:"tools"`
				Thinking map[string]string `json:"thinking"`
			}
			if req.Method != "POST" || req.URL.String() != model.BaseURL+"/chat/completions" ||
				json.NewDecoder(req.Body).Decode(&body) != nil || body.Model != model.Model || body.Tools != nil ||
				body.Thinking["type"] != "disabled" || len(body.Messages) != 2 || body.Messages[0].Content != aiSystem ||
				strings.Count(body.Messages[1].Content, "Synthetic Apricot Bakery") != 2 {
				t.Fatal("unexpected audit probe request")
			}
			content := `{"decision":"same_entity","confidence":1,"reasons":[{"text":"Both names match.","evidence":[{"member_id":1,"field":"name"},{"member_id":2,"field":"name"}]}]}`
			status := 200
			switch failure {
			case "status":
				status = 429
			case "evidence":
				content = strings.ReplaceAll(content, `"member_id":1`, `"member_id":9`)
			case "decision":
				content = strings.ReplaceAll(content, "same_entity", "different")
			case "malformed":
				content = "invalid"
			}
			response := map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]string{"content": content}}}}
			if failure != "usage" {
				response["usage"] = map[string]int{"prompt_tokens": 224, "completion_tokens": 71, "total_tokens": 295}
			}
			raw, _ := json.Marshal(response)
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(string(raw)))}, nil
		})}
		if ok := probeDuplicate(context.Background(), client, model); ok != (failure == "") || calls != 1 {
			t.Fatalf("probe %q ok=%v calls=%d", failure, ok, calls)
		}
	}
}
