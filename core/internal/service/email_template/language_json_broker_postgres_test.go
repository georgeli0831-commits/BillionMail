package email_template

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"billionmail-core/internal/service/askai"
)

// This opt-in integration test uses the real GenerateDraftJSON and brokerhttp
// transport, an HTTP broker stub on this host, and a private nonce PG schema.
// The stub never resolves or connects to a provider; all credentials are synthetic.
func TestLanguagePostgresJSONReasonThroughLocalBroker(t *testing.T) {
	db := languageFixture(t)
	ctx := context.Background()
	before, err := db.GetOne(ctx, `SELECT * FROM email_templates WHERE id=1`)
	if err != nil {
		t.Fatal(err)
	}
	original, _ := json.Marshal(before)

	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	var listener net.Listener
	var brokerURL string
	for _, address := range addresses {
		ip, _, parseErr := net.ParseCIDR(address.String())
		if parseErr != nil || ip.To4() == nil || !ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			continue
		}
		listener, err = net.Listen("tcp4", net.JoinHostPort(ip.String(), "8088"))
		if err == nil {
			brokerURL = "http://" + listener.Addr().String()
			break
		}
	}
	if listener == nil {
		t.Skip("requires an available local private-address broker fixture port 8088")
	}

	root := t.TempDir()
	if err = os.Mkdir(filepath.Join(root, "core"), 0700); err != nil {
		t.Fatal(err)
	}
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(filepath.Join(root, "core")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
	t.Setenv(askai.AIMasterKeyFileEnv, filepath.Join(root, "synthetic-master.key"))
	t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "true")
	t.Setenv("BILLIONMAIL_AI_BROKER_URL", brokerURL)
	brokerToken := strings.Repeat("a", 64)
	tokenPath := filepath.Join(root, "synthetic-broker.token")
	if err = os.WriteFile(tokenPath, []byte(brokerToken), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BILLIONMAIL_AI_BROKER_TOKEN_FILE", tokenPath)
	if err = askai.SetSupplierConfig("deepseek", "https://api.deepseek.com", "synthetic-translation-provider-key"); err != nil {
		t.Fatal(err)
	}
	if err = askai.SetSupplierStatus("deepseek", true); err != nil {
		t.Fatal(err)
	}
	if err = askai.AddModel("deepseek", "Synthetic translation", "synthetic-translation-model", 4096, []string{"llm"}); err != nil {
		t.Fatal(err)
	}

	var responseText atomic.Value
	responseText.Store("")
	var calls atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var envelope struct {
			Purpose, Method, URL string
			Headers              map[string]string
			Body                 []byte
		}
		if r.Method != "POST" || r.URL.Path != "/v1/request" || r.Header.Get("Authorization") != "Bearer "+brokerToken || json.NewDecoder(r.Body).Decode(&envelope) != nil || envelope.Purpose != "ai" || envelope.Method != "POST" || envelope.URL != "https://api.deepseek.com/chat/completions" || envelope.Headers["Authorization"] != "Bearer synthetic-translation-provider-key" {
			t.Error("request did not traverse the bounded synthetic broker envelope")
			http.Error(w, "synthetic refusal", http.StatusBadRequest)
			return
		}
		var request struct {
			Model          string                           `json:"model"`
			Stream         bool                             `json:"stream"`
			MaxTokens      int                              `json:"max_tokens"`
			Messages       []struct{ Role, Content string } `json:"messages"`
			ResponseFormat map[string]string                `json:"response_format"`
			Thinking       map[string]string                `json:"thinking"`
		}
		if json.Unmarshal(envelope.Body, &request) != nil || request.Model != "synthetic-translation-model" || request.Stream || request.MaxTokens != 4096 || request.ResponseFormat["type"] != "json_object" || request.Thinking["type"] != "disabled" || len(request.Messages) != 2 || request.Messages[0].Role != "system" || request.Messages[0].Content != translationSystem || request.Messages[1].Role != "user" {
			t.Error("translation request limits/JSON mode/prompt changed")
			http.Error(w, "synthetic refusal", http.StatusBadRequest)
			return
		}
		text := responseText.Load().(string)
		if text == "SYNTHETIC_VALID" {
			generated, generationErr := fakeLanguageModel(ctx, "", "", "", request.Messages[1].Content)
			if generationErr != nil {
				t.Error(generationErr)
				http.Error(w, "synthetic refusal", http.StatusBadRequest)
				return
			}
			text = generated
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": text}, "finish_reason": "stop"}}})
	}))
	server.Listener = listener
	server.Start()
	t.Cleanup(server.Close)

	for i, tc := range []struct{ raw, reason string }{
		{"", "JSON_EMPTY"}, {" \r\n\t", "JSON_EMPTY"},
		{`{"translations":[`, "JSON_SYNTAX"}, {`[]`, "JSON_TYPE"},
		{`{"translations":[{"id":"t0","text":7}]}`, "JSON_TYPE"},
		{`{"private_key_marker":"private_value_marker","translations":[]}`, "JSON_UNKNOWN_FIELD"},
		{`{"translations":[{"id":"t0","text":"Hello 21+","private_key_marker":"private_value_marker"}]}`, "JSON_UNKNOWN_FIELD"},
		{"SYNTHETIC_VALID", ""},
	} {
		responseText.Store(tc.raw)
		input := languageRequest(fmt.Sprintf("json_broker_contract_%02d", i))
		input.Supplier, input.Model = "deepseek", "synthetic-translation-model"
		previousCalls := calls.Load()
		job, runErr := translateLanguage(ctx, db, input, askai.GenerateDraftJSON)
		if runErr != nil || job == nil || calls.Load() != previousCalls+1 {
			t.Fatal("single broker generation did not finish", runErr)
		}
		if tc.reason == "" {
			if job.State != "completed" || job.ResultTemplateID == 0 {
				t.Fatal("valid JSON rejected", job)
			}
			copy, copyErr := db.GetOne(ctx, `SELECT content FROM email_templates WHERE id=?`, job.ResultTemplateID)
			if copyErr != nil || copy["content"].String() != `<p>Bonjour 21+ {{name}}</p>` {
				t.Fatal("valid translated structure changed", copyErr)
			}
		} else {
			if job.State != "failed" || job.ResultTemplateID != 0 || job.ErrorCode != "invalid_translation" || job.ValidationReason != tc.reason {
				t.Fatal("wrong closed JSON reason", job)
			}
			stored, storeErr := db.GetOne(ctx, `SELECT error_code FROM okwhip_email_translation_jobs WHERE key=?`, input.IdempotencyKey)
			if storeErr != nil || stored["error_code"].String() != "invalid_translation:"+tc.reason {
				t.Fatal("reason not persisted safely", storeErr)
			}
			public, _ := json.Marshal(job)
			if strings.Contains(string(public), "private_") || strings.Contains(string(public), "synthetic-translation-provider-key") {
				t.Fatal("model output or secret escaped")
			}
			countTemplates(t, db, 1)
		}
		replay, replayErr := translateLanguage(ctx, db, input, askai.GenerateDraftJSON)
		if replayErr != nil || replay.State != job.State || replay.ValidationReason != job.ValidationReason || calls.Load() != previousCalls+1 {
			t.Fatal("idempotent read retried generation", replayErr)
		}
		after, afterErr := db.GetOne(ctx, `SELECT * FROM email_templates WHERE id=1`)
		unchanged, _ := json.Marshal(after)
		if afterErr != nil || string(unchanged) != string(original) {
			t.Fatal("original source row changed", afterErr)
		}
	}
	countTemplates(t, db, 2)
	t.Logf("real local broker HTTP requests=%d; provider connections=0; nonce PG original preserved", calls.Load())
}
