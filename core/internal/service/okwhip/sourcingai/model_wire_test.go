package sourcingai

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestResearchUsesBoundedNonStreamingJSONWithoutTools(t *testing.T) {
	for _, supplier := range []string{"openai", "DeepSeek", "qwen", "claude"} {
		t.Run(supplier, func(t *testing.T) {
			var observed map[string]any
			client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				if request.URL.String() != "https://model.example/v1/chat/completions" || request.Header.Get("Authorization") != "Bearer synthetic-key" {
					t.Fatal("SDK did not use configured direct origin")
				}
				if json.NewDecoder(request.Body).Decode(&observed) != nil {
					t.Fatal("invalid SDK body")
				}
				body := `{"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"{\"findings\":[]}"}}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: request}, nil
			})}
			response, err := callWithClient(context.Background(), modelConfig{Supplier: supplier, Model: "synthetic-model", Key: "synthetic-key", BaseURL: "https://model.example/v1"}, modelRequest{Messages: []openai.ChatCompletionMessage{{Role: "user", Content: "Return JSON"}}, MaxOutput: 128}, client)
			if err != nil || response.Total != 15 {
				t.Fatal("actual existing SDK wire failed", err)
			}
			if observed["tools"] != nil || observed["stream"] == true || observed["model"] != "synthetic-model" {
				t.Fatal("model acquired tools or streaming")
			}
			field := "max_tokens"
			if supplier == "openai" {
				field = "max_completion_tokens"
			}
			if observed[field] != float64(128) {
				t.Fatal("output limit not set on expected provider field")
			}
			if supplier == "DeepSeek" {
				thinking, ok := observed["thinking"].(map[string]any)
				if !ok || thinking["type"] != "disabled" {
					t.Fatal("research must disable DeepSeek default thinking")
				}
			}
			if supplier == "qwen" && observed["enable_thinking"] != false {
				t.Fatal("research must disable Qwen default thinking")
			}
		})
	}
}

func TestTruncatedResponseKeepsKnownUsageButNeverPartialContent(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		calls++
		body := `{"choices":[{"index":0,"finish_reason":"length","message":{"role":"assistant","content":"{\"findings\":["}}],"usage":{"prompt_tokens":3000,"completion_tokens":4096,"total_tokens":7096}}`
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: request}, nil
	})}
	response, err := callWithClient(context.Background(), modelConfig{Supplier: "deepseek", Model: "synthetic", BaseURL: "https://model.example/v1"}, modelRequest{MaxOutput: 4096}, client)
	if !errors.Is(err, ErrOutputTruncated) || response.Content != "" || response.Total != 7096 || calls != 1 {
		t.Fatal("truncation must have one call, explicit error and known usage without accepted content", err)
	}
}
func TestProviderErrorIsSanitized(t *testing.T) {
	secret := "synthetic-provider-private-cause"
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 400, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"` + secret + `"}}`)), Request: request}, nil
	})}
	_, err := callWithClient(context.Background(), modelConfig{Supplier: "synthetic", Model: "m", BaseURL: "https://model.example/v1"}, modelRequest{MaxOutput: 128}, client)
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatal("provider private error leaked")
	}
}

func TestRealModelClientAcceptsTimeoutAndHonorsCancelledContext(t *testing.T) {
	// Exercise the actual constructor boundary without any network request.
	// The website API transport deliberately caps timeouts at thirty seconds.
	t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "false")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := callModel(ctx, modelConfig{Supplier: "deepseek", Model: "synthetic", BaseURL: "https://api.deepseek.com/v1"}, modelRequest{MaxOutput: 4096})
	if !errors.Is(err, context.Canceled) {
		t.Fatal("real model client rejected its own constructor contract", err)
	}
}
