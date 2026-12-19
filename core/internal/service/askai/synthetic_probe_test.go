package askai

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func TestSyntheticHTMLProbe(t *testing.T) {
	localAIFixture(t)
	if err := SaveSupplierConfig("deepseek", Supplier{BaseUrl: officialBase("deepseek"), ApiKey: "synthetic-test", Status: true}); err != nil {
		t.Fatal(err)
	}
	if err := AddModel("deepseek", "Example", "synthetic-model", 4096, nil); err != nil {
		t.Fatal(err)
	}
	const html = "<html><body><p>Sample catalogue ready.</p></body></html>"
	calls := 0
	content, finish := "Draft:\n"+html, "stop"
	stubAIClient(t, func(req *http.Request) (*http.Response, error) {
		calls++
		var payload map[string]any
		if req.Method != "POST" || req.URL.Host != "api.deepseek.com" || req.URL.Path != "/v1/chat/completions" ||
			json.NewDecoder(req.Body).Decode(&payload) != nil || payload["tools"] != nil || payload["model"] != "synthetic-model" ||
			payload["stream"] != false || payload["max_tokens"] != float64(256) {
			t.Fatal("unexpected synthetic generation request")
		}
		raw, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"finish_reason": finish, "message": map[string]string{"content": content}}}})
		return aiResponse(200, string(raw)), nil
	})
	if !SyntheticDeepSeekReady("synthetic-model") || calls != 0 {
		t.Fatal("preflight failed or made a request")
	}
	ctx := context.Background()
	if !ProbeHTMLTemplate(ctx, "synthetic-model") || calls != 1 {
		t.Fatal("complete HTML did not recover")
	}
	content = html + "<html>unfinished"
	if ProbeHTMLTemplate(ctx, "synthetic-model") || calls != 2 {
		t.Fatal("stale draft exposed or retried")
	}
	content, finish = html, "length"
	if ProbeHTMLTemplate(ctx, "synthetic-model") || calls != 3 {
		t.Fatal("truncated result accepted or retried")
	}
	if err := SetModelStatus("deepseek", "synthetic-model", false); err != nil {
		t.Fatal(err)
	}
	if SyntheticDeepSeekReady("synthetic-model") || ProbeHTMLTemplate(ctx, "synthetic-model") || calls != 3 {
		t.Fatal("disabled model allowed")
	}
}
