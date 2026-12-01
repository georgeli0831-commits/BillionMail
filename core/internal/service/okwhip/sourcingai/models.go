package sourcingai

import (
	"billionmail-core/internal/service/askai"
	"billionmail-core/internal/service/okwhip/sourcingweb"
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var supplierNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

type modelConfig struct {
	Supplier, Model, Key, BaseURL string
	MaxOutput                     int
}

func boundedSettings(supplier string) bool {
	directory, err := askai.SupplierSettingsDirectory(supplier)
	if err != nil {
		return false
	}
	for name, limit := range map[string]int64{"config.json": 64 << 10, "models.json": 1 << 20} {
		info, err := os.Lstat(filepath.Join(directory, name))
		if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
			return false
		}
	}
	return true
}

func readModel(supplier, model string) (modelConfig, error) {
	if !supplierNamePattern.MatchString(supplier) || len(model) == 0 || len(model) > 200 || strings.ContainsAny(model, "\x00\r\n") {
		return modelConfig{}, ErrInvalid
	}
	if !boundedSettings(supplier) {
		return modelConfig{}, ErrNotConfigured
	}
	config, err := askai.ReadSupplierConfig(supplier)
	if err != nil || config == nil || !config.Status || config.ApiKey == "" || len(config.ApiKey) > 8192 {
		return modelConfig{}, ErrNotConfigured
	}
	info := askai.GetModelInfo(supplier, model)
	if info == nil || !info.Status || info.MaxTokens <= 0 {
		return modelConfig{}, ErrNotConfigured
	}
	if _, err := sourcingweb.NewAPIClient(config.BaseUrl, 30*time.Second); err != nil {
		return modelConfig{}, ErrNotConfigured
	}
	max := info.MaxTokens
	if max > researchMaxOutput {
		max = researchMaxOutput
	}
	return modelConfig{Supplier: supplier, Model: model, Key: config.ApiKey, BaseURL: strings.TrimRight(config.BaseUrl, "/"), MaxOutput: max}, nil
}

// Metadata reads only existing local supplier/model files. It never triggers
// original cloud fallback, template synchronization or model-list HTTP calls.
func (s *Store) Metadata(ctx context.Context) (Status, error) {
	if err := s.ready(); err != nil {
		return Status{}, err
	}
	status := Status{Enabled: true, ResearchEnabled: ResearchEnabled(), Status: "not_configured", Models: []ModelChoice{}, TokenBudgetNote: "保守预留按输入字节与输出 token 上限计算；记录模型报告用量，不承诺统一计费或美元硬上限"}
	directory, err := os.Open(askai.SUPPLIER_CONFIG_PATH)
	if os.IsNotExist(err) {
		return status, nil
	}
	if err != nil {
		return status, ErrUnavailable
	}
	entries, readErr := directory.ReadDir(201)
	directory.Close()
	if readErr != nil && readErr != io.EOF {
		return status, ErrUnavailable
	}
	if len(entries) > 200 {
		return status, ErrUnavailable
	}
	for _, entry := range entries {
		if !entry.IsDir() || !supplierNamePattern.MatchString(entry.Name()) || !boundedSettings(entry.Name()) {
			continue
		}
		models := askai.GetModelList(entry.Name())
		if len(models) > 200 {
			return Status{}, ErrUnavailable
		}
		for _, model := range models {
			if !bounded(model.ModelId, 1, 200) {
				continue
			}
			if len(status.Models) >= 200 {
				return Status{}, ErrUnavailable
			}
			_, loadErr := s.loadModel(entry.Name(), model.ModelId)
			configured := loadErr == nil && ResearchEnabled()
			title := []rune(model.Title)
			if len(title) > 200 {
				title = title[:200]
			}
			status.Models = append(status.Models, ModelChoice{SupplierName: entry.Name(), ModelID: model.ModelId, Title: string(title), Configured: configured})
			status.Configured = status.Configured || configured
		}
	}
	if status.Configured {
		status.Status = "ready"
	}
	return status, nil
}
