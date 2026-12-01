package askai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestModelDiscoverySavedKeyFourProvidersAndTextFiltering(t *testing.T) {
	for _, item := range []struct{ provider, id, path string }{
		{"deepseek", "deepseek-flash", "/v1/models"},
		{"openai", "gpt-6-luna", "/v1/models"},
		{"claude", "claude-haiku-5-5", "/v1/models"},
		{"qwen", "qwen3.7-flash", "/compatible-mode/v1/models"},
	} {
		t.Run(item.provider, func(t *testing.T) {
			localAIFixture(t)
			if err := SetSupplierConfig(item.provider, officialBase(item.provider), "synthetic-key"); err != nil {
				t.Fatal(err)
			}
			calls := 0
			stubAIClient(t, func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != "GET" || r.URL.Path != item.path || r.URL.RawQuery != "" {
					t.Fatal("unexpected discovery operation")
				}
				if item.provider == "claude" {
					if r.Header.Get("X-Api-Key") != "synthetic-key" || r.Header.Get("Anthropic-Version") != "2026-10-21" || r.Header.Get("Authorization") != "" {
						t.Fatal("native Claude model auth missing")
					}
				} else if r.Header.Get("Authorization") != "Bearer synthetic-key" {
					t.Fatal("saved provider credential not used")
				}
				return aiResponse(200, `{"data":[{"id":"`+item.id+`","name":"Official text model"},{"id":"`+item.id+`"},{"id":"gpt-image-1"},{"id":"text-embedding-3-small"},{"id":"whisper-1"}]}`), nil
			})
			result, err := DiscoverModels(context.Background(), item.provider)
			if err != nil || calls != 1 || result.Source != "account" || len(result.Models) != 1 || result.Models[0].ModelId != item.id || result.Models[0].Title != "Official text model" || result.Models[0].Source != "account" || result.CheckedAt == 0 {
				t.Fatal("discovery did not return a current text model", result, err, calls)
			}
			stored, err := storedModels(item.provider)
			if err != nil || len(stored) != 1 || !stored[0].Status {
				t.Fatal("new model not saved for later use", stored, err)
			}
			config, _ := ReadSupplierConfig(item.provider)
			if config.Status {
				t.Fatal("discovery must not enable the supplier")
			}
			encoded, _ := json.Marshal(result)
			if strings.Contains(string(encoded), "synthetic-key") {
				t.Fatal("discovery leaked saved credential")
			}
		})
	}
}

func TestModelDiscoveryPreservesDisabledAndManualModels(t *testing.T) {
	localAIFixture(t)
	if err := SetSupplierConfig("openai", officialBase("openai"), "synthetic-key"); err != nil {
		t.Fatal(err)
	}
	if err := AddModel("openai", "Owner title", "gpt-6-luna", 2048, []string{"llm"}); err != nil {
		t.Fatal(err)
	}
	if err := SetModelStatus("openai", "gpt-6-luna", false); err != nil {
		t.Fatal(err)
	}
	if err := AddModel("openai", "Manual model", "manual-model", 4096, []string{"llm"}); err != nil {
		t.Fatal(err)
	}
	stubAIClient(t, func(*http.Request) (*http.Response, error) {
		return aiResponse(200, `{"data":[{"id":"gpt-6-luna"},{"id":"gpt-6.2-sol"}]}`), nil
	})
	result, err := DiscoverModels(context.Background(), "openai")
	if err != nil || len(result.Models) != 3 || result.Models[0].ModelId != "gpt-6.2-sol" {
		t.Fatal("current enabled account model must be first", result, err)
	}
	for _, model := range result.Models {
		if model.ModelId == "gpt-6-luna" && (model.Status || model.Title != "Owner title" || model.MaxTokens != 2048) {
			t.Fatal("saved owner preference overwritten", model)
		}
		if model.ModelId == "manual-model" && (!model.Status || model.Source != "saved") {
			t.Fatal("manual model lost")
		}
	}
	stubAIClient(t, func(*http.Request) (*http.Response, error) {
		return aiResponse(429, `{}`), nil
	})
	result, err = DiscoverModels(context.Background(), "openai")
	if err != nil {
		t.Fatal(err)
	}
	for _, model := range result.Models {
		if model.ModelId == "gpt-6-luna" && (model.Source != "saved" || model.Status || model.Title != "Owner title") {
			t.Fatal("preset fallback hid an existing saved model from management", model)
		}
	}
}

func TestModelDiscoveryPresetsNoKeyAndFailuresNeverOverwrite(t *testing.T) {
	for _, fixture := range []struct {
		name   string
		status int
		body   string
	}{
		{"no_key", 0, ""},
		{"unauthorized", 401, `{"error":"synthetic-key"}`},
		{"rate_limit", 429, `{"error":"synthetic-key"}`},
		{"empty", 200, `{"data":[]}`},
		{"bad_json", 200, `{"ok":true}`},
		{"too_big", 200, strings.Repeat("x", (1<<20)+1)},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			localAIFixture(t)
			key := "synthetic-key"
			if fixture.status == 0 {
				key = ""
			}
			if err := SetSupplierConfig("deepseek", officialBase("deepseek"), key); err != nil {
				t.Fatal(err)
			}
			if err := AddModel("deepseek", "Existing", "deepseek-manual", 512, []string{"llm"}); err != nil {
				t.Fatal(err)
			}
			dir, _ := supplierDirectory("deepseek", false)
			before, _ := os.ReadFile(filepath.Join(dir, "models.json"))
			calls := 0
			stubAIClient(t, func(*http.Request) (*http.Response, error) {
				calls++
				return aiResponse(fixture.status, fixture.body), nil
			})
			result, err := DiscoverModels(context.Background(), "deepseek")
			if err != nil || result.Source != "official_preset" || result.Warning == "" || len(result.Models) != 3 || result.CheckedAt != 0 || result.CheckedOn != modelCatalogCheckedOn || result.SourceURL == "" {
				t.Fatal("missing honest preset fallback", result, err)
			}
			wantCalls := 1
			if fixture.status == 0 {
				wantCalls = 0
			}
			if calls != wantCalls {
				t.Fatal("unexpected request/retry count", calls)
			}
			after, _ := os.ReadFile(filepath.Join(dir, "models.json"))
			if string(before) != string(after) {
				t.Fatal("failed discovery changed saved models")
			}
			encoded, _ := json.Marshal(result)
			if strings.Contains(string(encoded), "synthetic-key") {
				t.Fatal("upstream error leaked credential")
			}
		})
	}
}

func TestModelDiscoveryChangedCredentialDoesNotSaveStaleAccount(t *testing.T) {
	localAIFixture(t)
	if err := SetSupplierConfig("deepseek", officialBase("deepseek"), "synthetic-old"); err != nil {
		t.Fatal(err)
	}
	stubAIClient(t, func(*http.Request) (*http.Response, error) {
		if err := SetSupplierConfig("deepseek", officialBase("deepseek"), "synthetic-new"); err != nil {
			t.Fatal(err)
		}
		return aiResponse(200, `{"data":[{"id":"deepseek-flash"}]}`), nil
	})
	result, err := DiscoverModels(context.Background(), "deepseek")
	if err != nil || result.Source != "official_preset" || !strings.Contains(result.Warning, "已更新") {
		t.Fatal(result, err)
	}
	models, err := storedModels("deepseek")
	if err != nil || len(models) != 0 {
		t.Fatal("stale response persisted", models, err)
	}
}

func TestModelDiscoveryAndProbePreserveFullSavedList(t *testing.T) {
	localAIFixture(t)
	if err := SetSupplierConfig("deepseek", officialBase("deepseek"), "synthetic-key"); err != nil {
		t.Fatal(err)
	}
	models := make([]ModelInfo, 1000)
	for i := range models {
		id := fmt.Sprintf("deepseek-manual-%04d", i)
		models[i] = ModelInfo{ModelId: id, SupplierName: "deepseek", Title: id, Status: true, MaxTokens: 512, Capability: []string{"llm"}}
	}
	dir, _ := supplierDirectory("deepseek", false)
	path := filepath.Join(dir, "models.json")
	if err := saveModelsToFile(path, models); err != nil {
		t.Fatal(err)
	}
	stubAIClient(t, func(r *http.Request) (*http.Response, error) {
		if r.Method == "GET" {
			return aiResponse(200, `{"data":[{"id":"deepseek-flash"}]}`), nil
		}
		return aiResponse(200, `{"choices":[{"message":{"role":"assistant","content":"OK"}}]}`), nil
	})
	result, err := DiscoverModels(context.Background(), "deepseek")
	if err != nil || len(result.Models) > 1000 || !strings.Contains(result.Warning, "1000") {
		t.Fatal("full model store must remain bounded and explain the limit", result, err)
	}
	probe, err := GenerateTest(context.Background(), "deepseek", "deepseek-flash", "")
	if err != nil || probe.Content != "OK" || probe.ModelSaved || probe.Warning == "" {
		t.Fatal("full store must preserve actual test success without claiming persistence", probe, err)
	}
	saved, err := storedModels("deepseek")
	if err != nil || len(saved) != len(models) {
		t.Fatal("saved model list exceeded its read limit", len(saved), err)
	}
	for i := range saved {
		if saved[i].ModelId != models[i].ModelId {
			t.Fatal("saved model preference lost at capacity")
		}
	}
}
