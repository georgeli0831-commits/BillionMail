package email_template

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	languages "billionmail-core/internal/service/email_template"
	"billionmail-core/internal/service/middlewares"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

// Use the real registered GF handler and validation rather than decoding JSON
// directly: GF validates the original request map as well as the bound struct.
func TestTranslationHTTPBindsBrowserModelChoiceToService(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	received := make(chan languages.TranslateTemplateInput, 8)
	controller := &ControllerV1{translateLanguage: func(ctx context.Context, input languages.TranslateTemplateInput) (*languages.TranslationJob, error) {
		if ghttp.RequestFromCtx(ctx) == nil {
			t.Error("translation service did not receive the HTTP request context")
		}
		received <- input
		return &languages.TranslationJob{Key: input.IdempotencyKey, State: "completed", ResultTemplateID: 3}, nil
	}}
	server := g.Server(fmt.Sprintf("translation-binding-%d", time.Now().UnixNano()))
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	server.SetLogStdout(false)
	server.Group("/api", func(group *ghttp.RouterGroup) {
		group.Middleware(middlewares.HandleApiResponse)
		group.Bind(controller)
	})
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown() })
	client := http.Client{Timeout: 3 * time.Second}
	post := func(body string) []byte {
		t.Helper()
		response, err := client.Post(fmt.Sprintf("http://127.0.0.1:%d/api/email_template/translate", server.GetListenedPort()), "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		raw, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode != http.StatusOK {
			t.Fatalf("unexpected HTTP response: status=%d body=%s err=%v", response.StatusCode, raw, err)
		}
		return raw
	}
	// This is the existing browser API contract, including the retry-stable key.
	fixture, err := os.ReadFile("testdata/translation-request.json")
	if err != nil {
		t.Fatal(err)
	}
	request := string(fixture)
	raw := post(request)
	var response struct {
		Success bool `json:"success"`
		Data    struct {
			State string `json:"state"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &response) != nil || !response.Success || response.Data.State != "completed" || len(received) != 1 {
		t.Fatalf("browser translation request did not reach the service: response=%s calls=%d", raw, len(received))
	}
	want := languages.TranslateTemplateInput{TemplateID: 2, SourceLanguage: "auto", TargetLanguage: "zh-CN", Supplier: "deepseek", Model: "deepseek-flash", IdempotencyKey: "synthetic-translation-binding"}
	if got := <-received; got != want {
		t.Fatalf("browser-selected supplier/model or translation parameters changed: got=%+v want=%+v", got, want)
	}
	// A missing selection must still fail validation before the service can run.
	for _, missing := range []string{`,"supplier_name":"deepseek"`, `,"model_id":"deepseek-flash"`} {
		raw = post(strings.Replace(request, missing, "", 1))
		if bytes.Contains(raw, []byte(`"success":true`)) || len(received) != 0 {
			t.Fatalf("missing model selection reached translation service: response=%s calls=%d", raw, len(received))
		}
	}
}
