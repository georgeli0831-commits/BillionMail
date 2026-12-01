package askai

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type localAIRoundTrip func(*http.Request) (*http.Response, error)

func (f localAIRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func stubAIClient(t *testing.T, fn localAIRoundTrip) {
	t.Helper()
	previous := newAIClient
	newAIClient = func(timeout time.Duration) (*http.Client, error) {
		return &http.Client{Transport: fn, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
	}
	t.Cleanup(func() { newAIClient = previous })
}

func aiResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestLocalAIFourOfficialSuppliersSingleBoundedGeneration(t *testing.T) {
	localAIFixture(t)
	calls := 0
	stubAIClient(t, func(request *http.Request) (*http.Response, error) {
		calls++
		if request.Method != "POST" || !strings.HasSuffix(request.URL.Path, "/chat/completions") {
			t.Fatal("generation did not use compatible SDK completion endpoint")
		}
		if !strings.HasPrefix(request.Header.Get("Authorization"), "Bearer synthetic-") {
			t.Fatal("saved credential not supplied to approved client")
		}
		var body map[string]any
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["tools"] != nil || body["functions"] != nil || body["stream"] == true {
			t.Fatal("generation test must not gain tools, research or streaming")
		}
		if request.URL.Host == "api.openai.com" {
			if body["max_completion_tokens"] != float64(256) {
				t.Fatal("OpenAI output cap missing")
			}
		} else if body["max_tokens"] != float64(256) {
			t.Fatal("compatible output cap missing")
		}
		if request.URL.Host == "api.deepseek.com" {
			thinking, ok := body["thinking"].(map[string]any)
			if !ok || thinking["type"] != "disabled" {
				t.Fatal("short DeepSeek probe must disable default thinking")
			}
		}
		if request.URL.Host == "dashscope-intl.aliyuncs.com" && body["enable_thinking"] != false {
			t.Fatal("short Qwen probe must disable default thinking")
		}
		if _, ok := request.Context().Deadline(); !ok {
			t.Fatal("generation deadline missing")
		}
		return aiResponse(200, `{"id":"synthetic","model":"manual-model","choices":[{"index":0,"message":{"role":"assistant","content":"合成测试 café"},"finish_reason":"stop"}],"usage":{"prompt_tokens":4,"completion_tokens":3,"total_tokens":7}}`), nil
	})
	for _, name := range []string{"openai", "deepseek", "qwen", "claude"} {
		if err := SetSupplierConfig(name, officialBase(name), "synthetic-"+name); err != nil {
			t.Fatal(err)
		}
		if calls != 0 {
			t.Fatal("saving configuration initiated network")
		}
	}
	for index, name := range []string{"openai", "deepseek", "qwen", "claude"} {
		result, err := GenerateTest(context.Background(), name, "manual-model", "synthetic prompt")
		if err != nil || result.Content != "合成测试 café" || result.Model != "manual-model" || result.Usage.TotalTokens != 7 || !result.ModelSaved {
			t.Fatal("generation probe failed", name, err)
		}
		if calls != index+1 {
			t.Fatal("generation probe retried or called a tool")
		}
	}
	_ = Models("")
	_ = Models("openai")
	if calls != 4 {
		t.Fatal("model metadata read initiated network")
	}
}

func TestLocalAIModelsValidationRejects404AndInvalidStructures(t *testing.T) {
	localAIFixture(t)
	if err := SetSupplierConfig("openai", officialBase("openai"), "synthetic-private-key"); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []struct {
		name    string
		status  int
		body    string
		success bool
	}{
		{"valid", 200, `{"data":[{"id":"manual-model"}]}`, true},
		{"empty_valid", 200, `{"data":[]}`, true},
		{"not_found", 404, `{"error":"synthetic-private-key"}`, false},
		{"unauthorized", 401, `{"error":"synthetic-private-key"}`, false},
		{"wrong_shape", 200, `{"ok":true}`, false},
		{"missing_id", 200, `{"data":[{}]}`, false},
		{"too_big", 200, strings.Repeat("x", (1<<20)+1), false},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			calls := 0
			stubAIClient(t, func(request *http.Request) (*http.Response, error) {
				calls++
				if request.Method != "GET" || request.URL.Path != "/v1/models" || request.Header.Get("Authorization") != "Bearer synthetic-private-key" {
					t.Fatal("testing must be one authenticated models request")
				}
				return aiResponse(fixture.status, fixture.body), nil
			})
			err := Testing("openai", officialBase("openai"), "")
			if (err == nil) != fixture.success || calls != 1 {
				t.Fatal("unexpected connection-test result", err, calls)
			}
			if err != nil && strings.Contains(err.Error(), "synthetic-private-key") {
				t.Fatal("upstream error leaked key")
			}
		})
	}
}

func TestLocalAIUnsafeOriginsAndFailuresNeverRetry(t *testing.T) {
	localAIFixture(t)
	calls := 0
	stubAIClient(t, func(*http.Request) (*http.Response, error) {
		calls++
		return aiResponse(429, `{"error":{"message":"synthetic-secret"}}`), nil
	})
	for _, base := range []string{"http://api.openai.com/v1", "https://api.openai.com.evil.invalid/v1", "https://127.0.0.1/v1", "https://api.openai.com:443/v1", "https://api.openai.com/v1?x=y", "https://api.openai.com/v1/../x", "https://user@api.openai.com/v1", "https://api.deepseek.com/v1"} {
		if err := SetSupplierConfig("openai", base, "synthetic-secret"); err == nil {
			t.Fatal("unsafe/mismatched API origin accepted", base)
		}
	}
	if calls != 0 {
		t.Fatal("invalid origin was contacted")
	}
	if err := SetSupplierConfig("openai", officialBase("openai"), "synthetic-secret"); err != nil {
		t.Fatal(err)
	}
	_, err := GenerateTest(context.Background(), "openai", "manual-model", "synthetic prompt")
	if err == nil || strings.Contains(err.Error(), "synthetic-secret") || calls != 1 {
		t.Fatal("generation error was retried or unsanitized")
	}
}
