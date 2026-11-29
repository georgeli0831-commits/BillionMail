package sourcingai

import (
	"billionmail-core/internal/service/askai"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gogf/gf/v2/database/gdb"
)

func TestMetadataReadsExistingBoundedSettingsWithoutSecretsOrFallback(t *testing.T) {
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_U5_ENABLED", "BILLIONMAIL_OKWHIP_U5_RESEARCH_ENABLED", "BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(flag, "true")
	}
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if os.Mkdir(filepath.Join(root, "core"), 0700) != nil {
		t.Fatal("temp core")
	}
	if os.Chdir(filepath.Join(root, "core")) != nil {
		t.Fatal("temp cwd")
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
	supplier := filepath.Join(root, "conf", "supplier", "openai")
	if os.MkdirAll(supplier, 0700) != nil {
		t.Fatal("temp settings")
	}
	secret := "synthetic-secret-not-metadata"
	config, _ := json.Marshal(askai.Supplier{SupplierName: "openai", SupplierTitle: "Synthetic", ApiKey: secret, BaseUrl: "https://model.example/v1", Status: true})
	models, _ := json.Marshal([]askai.ModelInfo{{Title: strings.Repeat("名", 300), ModelId: "synthetic-model", Status: true, MaxTokens: 2048}})
	if os.WriteFile(filepath.Join(supplier, "config.json"), config, 0600) != nil || os.WriteFile(filepath.Join(supplier, "models.json"), models, 0600) != nil {
		t.Fatal("temp files")
	}
	db, err := gdb.New(gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "unused", Name: "unused"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) }) // No connection/query is made.
	store := NewStore(db)
	syncBefore := askai.IsSyncTemplateToConfig
	metadata, err := store.Metadata(context.Background())
	if err != nil || !metadata.Configured || metadata.Status != "ready" || len(metadata.Models) != 1 {
		t.Fatal("existing configured model unavailable", err)
	}
	raw, _ := json.Marshal(metadata)
	if strings.Contains(string(raw), secret) || strings.Contains(string(raw), "model.example") || len([]rune(metadata.Models[0].Title)) != 200 || askai.IsSyncTemplateToConfig != syncBefore {
		t.Fatal("metadata disclosed settings or triggered template synchronization")
	}
	if os.WriteFile(filepath.Join(supplier, "models.json"), []byte(strings.Repeat(" ", 1<<20+1)), 0600) != nil {
		t.Fatal("oversize sample")
	}
	metadata, err = store.Metadata(context.Background())
	if err != nil || metadata.Configured || len(metadata.Models) != 0 {
		t.Fatal("oversized private settings were read as models")
	}
	if _, err := readModel("openai", "synthetic-model"); err != ErrNotConfigured {
		t.Fatal("oversized model configuration accepted")
	}
}
