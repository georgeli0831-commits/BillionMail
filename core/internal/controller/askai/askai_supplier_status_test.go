package askai

import (
	v1 "billionmail-core/api/askai/v1"
	service "billionmail-core/internal/service/askai"
	"billionmail-core/internal/service/public"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalAISupplierModelMutationReportsActualResult(t *testing.T) {
	public.SetCache("language", "zh", 60)
	t.Cleanup(func() { public.RemoveCache("language") })
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "core"), 0700); err != nil {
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
	t.Setenv(service.AIMasterKeyFileEnv, filepath.Join(root, "private", "master.key"))
	c := NewV1()
	bad, err := c.AddModel(context.Background(), &v1.AddModelReq{SupplierName: "../invalid", ModelId: "synthetic-model", MaxTokens: 256})
	if err != nil || bad.Success {
		t.Fatal("failed model creation reported success")
	}
	if err = service.SetSupplierConfig("openai", "https://api.openai.com/v1", "synthetic-key"); err != nil {
		t.Fatal(err)
	}
	created, err := c.AddModel(context.Background(), &v1.AddModelReq{SupplierName: "openai", Title: "Synthetic", ModelId: "synthetic-model", MaxTokens: 256, Capability: []string{"llm"}})
	if err != nil || !created.Success {
		t.Fatal("valid model creation did not report success", err)
	}
	removed, err := c.RemoveModel(context.Background(), &v1.RemoveModelReq{SupplierName: "openai", ModelId: "synthetic-model"})
	if err != nil || !removed.Success {
		t.Fatal("successful deletion reported missing model", err)
	}
	if len(service.Models("openai")) != 0 {
		t.Fatal("deleted model remained persisted")
	}
}
