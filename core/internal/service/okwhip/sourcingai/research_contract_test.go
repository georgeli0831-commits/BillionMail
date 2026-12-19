package sourcingai

import (
	"billionmail-core/internal/service/okwhip/sourcingweb"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestResearchPromptPublishesExactContractAndAValidExample(t *testing.T) {
	for _, target := range []string{"", targetWhatsApp} {
		prompt := modelPromptForTarget("Synthetic", nil, 4096, target).Messages[0].Content
		for _, required := range []string{
			`Each finding has exactly five string members, each exactly once: "field", "value", "label", "quote", "source_url"`,
			`Never repeat a member name in an object`,
			`Use only the supplied Pages`,
			`quote is a non-empty excerpt copied character for character from that page's Text`,
			`Without such a quote, omit the finding; if nothing is supported, return {"findings":[]}`,
			`Never fill a value without evidence`,
			researchExampleOutput,
		} {
			if !strings.Contains(prompt, required) {
				t.Fatal("prompt lacks contract clause", target, required)
			}
		}
		// The old union placeholder looked like a value the model could copy.
		if strings.Contains(prompt, "company_type|entity_role") || strings.Contains(prompt, "fact|inference|unknown") {
			t.Fatal("prompt still teaches a union placeholder instead of a concrete example")
		}
		page := sourcingweb.Page{SourceURL: researchExampleURL, Text: researchExampleText, RetrievedAt: time.Now().Unix()}
		validated, err := validateOutputDetailedForTarget(researchExampleOutput, []sourcingweb.Page{page}, target, "bakery.example")
		if err != nil || len(validated.Findings) != 2 || len(validated.Warnings) != 0 {
			t.Fatal("published example is not valid under the unchanged strict validator", target, err)
		}
	}
}

// The real HTTP client and wire format are exercised against a local stand-in
// provider; persistence and accounting run against the isolated PG fixture.
func researchOverHTTP(t *testing.T, content string) (*aiFixture, Run, int64) {
	t.Helper()
	return researchHTTPFixture(t, "qwen", researchExampleOutput, content)
}

func researchHTTPFixture(t *testing.T, supplier, example, content string) (*aiFixture, Run, int64) {
	t.Helper()
	f := newAIFixture(t)
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		var body struct {
			Messages []struct{ Role, Content string } `json:"messages"`
		}
		if r.URL.Path != "/v1/chat/completions" || json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Messages) != 2 || body.Messages[0].Role != "system" || !strings.Contains(body.Messages[0].Content, example) || !strings.Contains(body.Messages[1].Content, "https://example.com/") {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		encoded, _ := json.Marshal(content)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":%s}}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`, encoded)
	}))
	t.Cleanup(server.Close)
	f.store.loadModel = func(string, string) (modelConfig, error) {
		return modelConfig{Supplier: supplier, Model: "synthetic-model", Key: "synthetic-key", BaseURL: server.URL + "/v1", MaxOutput: 1024}, nil
	}
	f.store.modelCall = func(ctx context.Context, model modelConfig, request modelRequest) (modelResponse, error) {
		f.modelCalls.Add(1)
		return callWithClient(ctx, model, request, server.Client())
	}
	run, err := f.store.Start(context.Background(), f.input("research"), f.p, f.actor("contract-http-start"))
	if err != nil {
		t.Fatal(err)
	}
	f.startRuntime(t)
	return f, f.wait(t, run.ID, "success", "partial", "failed"), requests.Load()
}

func TestResearchContractOverHTTPKeepsStrictRejectionsWithoutRetry(t *testing.T) {
	const quote = "We operate a bakery and use whipped cream."
	for _, item := range []struct {
		name, content string
		reason        OutputErrorReason
	}{
		{"duplicate-member", `{"findings":[{"field":"products","value":"whipped cream","label":"fact","quote":"` + quote + `","quote":"` + quote + `","source_url":"https://example.com/"}]}`, OutputJSONDuplicate},
		{"empty-quote", `{"findings":[{"field":"products","value":"whipped cream","label":"fact","quote":"","source_url":"https://example.com/"}]}`, OutputQuoteEmpty},
	} {
		t.Run(item.name, func(t *testing.T) {
			f, run, requests := researchOverHTTP(t, item.content)
			if requests != 1 || f.modelCalls.Load() != 1 {
				t.Fatal("structural failure was retried or skipped", requests)
			}
			if run.ErrorCode != "MODEL_OUTPUT_INVALID" || run.OutputErrorReason != item.reason || run.Budget.UsageUncertain || run.Budget.ReportedTotalTokens != 15 {
				t.Fatal("strict reason, visibility or known usage lost", run.ErrorCode, run.OutputErrorReason)
			}
			result, err := f.store.Result(context.Background(), run.ID, f.p)
			if err != nil || len(result.Companies) != 1 || result.Companies[0].OutputErrorReason != item.reason || len(result.Companies[0].Findings) != 0 {
				t.Fatal("company failure hidden or invalid finding exposed")
			}
			if f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_evidence`) != 0 || f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 {
				t.Fatal("invalid output changed evidence or contacts")
			}
		})
	}
}

func TestResearchContractOverHTTPPersistsExampleShapedFindings(t *testing.T) {
	content := `{"findings":[{"field":"company_type","value":"bakery","label":"inference","quote":"We operate a bakery and use whipped cream.","source_url":"https://example.com/"},{"field":"products","value":"whipped cream","label":"fact","quote":"We operate a bakery and use whipped cream.","source_url":"https://example.com/"},{"field":"email","value":"sales@example.com","label":"fact","quote":"Email sales@example.com.","source_url":"https://example.com/"}]}`
	f, run, requests := researchOverHTTP(t, content)
	if run.Status != "success" || run.ErrorCode != "" || requests != 1 || run.Budget.ReportedTotalTokens != 15 {
		t.Fatal("valid contract output did not complete in one call", run.Status, run.ErrorCode, requests)
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_evidence WHERE data->>'source_url'='https://example.com/' AND COALESCE(data->>'excerpt','')<>''`) < 3 || f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 {
		t.Fatal("valid findings were not persisted as quoted evidence, or contacts changed")
	}
}
