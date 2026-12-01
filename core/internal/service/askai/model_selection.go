package askai

import (
	"errors"
	"path/filepath"
)

// A successful explicit probe makes a newly discovered model usable in the
// original editor without asking for its identifier a second time. Existing
// disabled models and supplier status are never implicitly enabled.
func saveTestedModel(supplier, model string, tested *Supplier) (bool, error) {
	modelStoreMu.Lock()
	defer modelStoreMu.Unlock()
	supplierStoreMu.Lock()
	defer supplierStoreMu.Unlock()
	current, err := ReadSupplierConfig(supplier)
	if err != nil {
		return false, err
	}
	if current.ApiKey != tested.ApiKey || current.BaseUrl != tested.BaseUrl {
		return false, errLocalSecret
	}
	models, err := storedModels(supplier)
	if err != nil {
		return false, err
	}
	for _, item := range models {
		if item.ModelId == model {
			return true, nil
		}
	}
	if len(models) >= 1000 {
		return false, errors.New("模型配置达到 1000 项上限")
	}
	models = append(models, ModelInfo{SupplierName: canonicalSupplier(supplier), ModelId: model, Title: model,
		MaxTokens: 8192, Capability: []string{"llm"}, Status: true})
	dir, err := supplierDirectory(supplier, true)
	if err != nil {
		return false, err
	}
	if err = saveModelsToFile(filepath.Join(dir, "models.json"), models); err != nil {
		return false, err
	}
	return true, nil
}
