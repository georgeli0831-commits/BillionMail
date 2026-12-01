package askai

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSuccessfulPresetProbeSavesModelWithoutEnablingSupplier(t *testing.T) {
	localAIFixture(t)
	if err := SetSupplierConfig("deepseek", officialBase("deepseek"), "synthetic-key"); err != nil {
		t.Fatal(err)
	}
	stubAIClient(t, func(*http.Request) (*http.Response, error) {
		return aiResponse(200, `{"choices":[{"message":{"role":"assistant","content":"OK"}}],"usage":{"total_tokens":5}}`), nil
	})
	result, err := GenerateTest(context.Background(), "deepseek", "deepseek-flash", "")
	if err != nil || !result.ModelSaved || result.Content != "OK" {
		t.Fatal(result, err)
	}
	models, err := storedModels("deepseek")
	if err != nil || len(models) != 1 || models[0].ModelId != "deepseek-flash" || !models[0].Status {
		t.Fatal(models, err)
	}
	config, _ := ReadSupplierConfig("deepseek")
	if config.Status {
		t.Fatal("probe must not enable supplier")
	}
	if err := SetModelStatus("deepseek", "deepseek-flash", false); err != nil {
		t.Fatal(err)
	}
	if _, err := GenerateTest(context.Background(), "deepseek", "deepseek-flash", ""); err != nil {
		t.Fatal(err)
	}
	models, _ = storedModels("deepseek")
	if len(models) != 1 || models[0].Status {
		t.Fatal("probe overwrote existing disabled preference")
	}
}

func TestModelFileWriteLimitPreservesReadableOwnerSettings(t *testing.T) {
	localAIFixture(t)
	if err := AddModel("deepseek", "Owner title", "deepseek-flash", 512, []string{"llm"}); err != nil {
		t.Fatal(err)
	}
	dir, _ := supplierDirectory("deepseek", false)
	path := filepath.Join(dir, "models.json")
	before, _ := os.ReadFile(path)
	if err := SetModelTitle("deepseek", "deepseek-flash", strings.Repeat("x", 1<<20)); err == nil {
		t.Fatal("model file must not exceed its reader budget")
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(before) {
		t.Fatal("oversized save replaced readable owner settings")
	}
}

func TestProbeFailureAndChangedKeyDoNotPersistModels(t *testing.T) {
	localAIFixture(t)
	if err := SetSupplierConfig("deepseek", officialBase("deepseek"), "synthetic-key"); err != nil {
		t.Fatal(err)
	}
	stubAIClient(t, func(*http.Request) (*http.Response, error) {
		return aiResponse(401, `{"error":"synthetic-key"}`), nil
	})
	if _, err := GenerateTest(context.Background(), "deepseek", "deepseek-flash", ""); err == nil {
		t.Fatal("failure reported success")
	}
	models, _ := storedModels("deepseek")
	if len(models) != 0 {
		t.Fatal("failed model persisted")
	}
	stubAIClient(t, func(*http.Request) (*http.Response, error) {
		if err := SetSupplierConfig("deepseek", officialBase("deepseek"), "synthetic-new"); err != nil {
			t.Fatal(err)
		}
		return aiResponse(200, `{"choices":[{"message":{"role":"assistant","content":"OK"}}]}`), nil
	})
	result, err := GenerateTest(context.Background(), "deepseek", "deepseek-flash", "")
	if err != nil || result.ModelSaved || result.Warning == "" {
		t.Fatal(result, err)
	}
	models, _ = storedModels("deepseek")
	if len(models) != 0 {
		t.Fatal("old account result persisted after config change")
	}
}
