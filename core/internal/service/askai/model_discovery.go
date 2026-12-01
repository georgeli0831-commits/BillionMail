package askai

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var modelStoreMu sync.Mutex

const modelCatalogCheckedOn = "2026-12-01"

type DiscoveredModel struct {
	ModelInfo
	Source string `json:"source"`
}

type ModelDiscovery struct {
	Models    []DiscoveredModel `json:"models"`
	Source    string            `json:"source"`
	Warning   string            `json:"warning,omitempty"`
	CheckedAt int64             `json:"checked_at"`
	CheckedOn string            `json:"checked_on"`
	SourceURL string            `json:"source_url,omitempty"`
}

// These are text-generation presets checked against official documentation.
// They are suggestions, never a claim about the current account or region.
func officialModelPresets(supplier string) ([]ModelInfo, string) {
	entries := map[string][]string{
		"deepseek": {"deepseek-flash", "deepseek-v4-pro"},
		"openai":   {"gpt-6-luna", "gpt-6.2-sol", "gpt-6.2-astra"},
		"claude":   {"claude-haiku-5-5", "claude-sonnet-5-5", "claude-opus-5-5"},
		"qwen":     {"qwen3.7-flash", "qwen3.7-plus", "qwen4-max"},
	}
	sources := map[string]string{
		"deepseek": "https://api-docs.deepseek.com/quick_start/pricing/",
		"openai":   "https://developers.openai.com/api/docs/models",
		"claude":   "https://platform.claude.com/docs/en/models/overview",
		"qwen":     "https://www.alibabacloud.com/help/en/model-studio/context-cache",
	}
	result := []ModelInfo{}
	for _, id := range entries[supplier] {
		result = append(result, ModelInfo{Title: id, SupplierName: supplier, ModelId: id, MaxTokens: 8192, Capability: []string{"llm"}, Status: true})
	}
	return result, sources[supplier]
}

// Raw stored intent is used for edits: GetModelList masks status when a supplier
// is disabled, and must not turn that temporary mask into a saved preference.
func storedModels(supplier string) ([]ModelInfo, error) {
	dir, err := supplierDirectory(supplier, false)
	if os.IsNotExist(err) {
		return []ModelInfo{}, nil
	}
	if err != nil {
		return nil, err
	}
	raw, err := privateRegularRead(filepath.Join(dir, "models.json"), 1<<20, false)
	if os.IsNotExist(err) {
		return []ModelInfo{}, nil
	}
	if err != nil {
		return nil, err
	}
	var models []ModelInfo
	if json.Unmarshal(raw, &models) != nil || len(models) > 1000 {
		return nil, errors.New("模型配置读取失败，请检查已保存的模型文件")
	}
	for _, model := range models {
		if !validModelID(model.ModelId) {
			return nil, errors.New("模型配置格式无效")
		}
	}
	return models, nil
}

func nonTextModel(id string) bool {
	id = strings.ToLower(id)
	for _, excluded := range []string{"embedding", "moderation", "whisper", "dall-e", "sora", "realtime", "transcrib", "-tts", "-asr", "-image", "-audio", "-speech", "-codex"} {
		if strings.Contains(id, excluded) {
			return true
		}
	}
	return false
}

func textModel(supplier, id string) bool {
	if nonTextModel(id) {
		return false
	}
	id = strings.ToLower(id)
	switch supplier {
	case "openai":
		return strings.HasPrefix(id, "gpt-") || strings.HasPrefix(id, "ft:gpt-") || strings.HasPrefix(id, "chatgpt-") || strings.HasPrefix(id, "o1") || strings.HasPrefix(id, "o3") || strings.HasPrefix(id, "o4")
	case "claude":
		return strings.HasPrefix(id, "claude-")
	case "deepseek":
		return strings.HasPrefix(id, "deepseek-")
	case "qwen":
		return strings.HasPrefix(id, "qwen")
	default:
		return true
	}
}

func savedTextModel(supplier string, model ModelInfo) bool {
	if nonTextModel(model.ModelId) {
		return false
	}
	for _, capability := range model.Capability {
		if capability == "llm" {
			return true
		}
	}
	return len(model.Capability) == 0 && textModel(supplier, model.ModelId)
}

func displayModel(supplier string, model ModelInfo) ModelInfo {
	model.SupplierName = supplier
	if model.Title == "" {
		model.Title = model.ModelId
	}
	if model.MaxTokens < 1 {
		model.MaxTokens = 8192
	}
	if len(model.Capability) == 0 {
		model.Capability = []string{"llm"}
	}
	return model
}

func mergedDiscovered(supplier string, incoming, saved []ModelInfo, source string) []DiscoveredModel {
	result := []DiscoveredModel{}
	existing, seen := map[string]ModelInfo{}, map[string]bool{}
	for _, model := range saved {
		existing[model.ModelId] = model
	}
	for _, model := range incoming {
		if seen[model.ModelId] || !textModel(supplier, model.ModelId) {
			continue
		}
		modelSource := source
		if old, ok := existing[model.ModelId]; ok {
			model = old
			if source == "official_preset" {
				modelSource = "saved"
			}
		}
		model = displayModel(supplier, model)
		result = append(result, DiscoveredModel{ModelInfo: model, Source: modelSource})
		seen[model.ModelId] = true
	}
	for _, model := range saved {
		if seen[model.ModelId] || !savedTextModel(supplier, model) {
			continue
		}
		model = displayModel(supplier, model)
		result = append(result, DiscoveredModel{ModelInfo: model, Source: "saved"})
		seen[model.ModelId] = true
	}
	presets, _ := officialModelPresets(supplier)
	rank := map[string]int{}
	for i, model := range presets {
		rank[model.ModelId] = i + 1
	}
	sort.SliceStable(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if a.Status != b.Status {
			return a.Status
		}
		if (a.Source == "account") != (b.Source == "account") {
			return a.Source == "account"
		}
		ar, br := rank[a.ModelId], rank[b.ModelId]
		if ar != br {
			return ar > 0 && (br == 0 || ar < br)
		}
		return false
	})
	if len(result) > 1000 {
		result = result[:1000]
	}
	return result
}

// DiscoverModels makes one explicit model-list request with the saved key.
// It never generates text, retries, enables a supplier or overwrites saved
// model titles/status. Failed discovery leaves the stored list untouched.
func DiscoverModels(ctx context.Context, supplier string) (*ModelDiscovery, error) {
	supplier = canonicalSupplier(supplier)
	if !supplierIDPattern.MatchString(supplier) {
		return nil, errors.New("供应商标识无效")
	}
	presets, sourceURL := officialModelPresets(supplier)
	modelStoreMu.Lock()
	saved, err := storedModels(supplier)
	modelStoreMu.Unlock()
	if err != nil {
		return nil, errors.New("已保存模型读取失败，未修改配置")
	}
	result := &ModelDiscovery{Source: "official_preset", CheckedOn: modelCatalogCheckedOn, SourceURL: sourceURL}
	result.Models = mergedDiscovered(supplier, presets, saved, "official_preset")
	if len(presets) == 0 {
		result.Source = "saved"
	}
	config, err := ReadSupplierConfig(supplier)
	if err != nil || config == nil || config.ApiKey == "" {
		result.Warning = "请先保存 API Key；官方预设尚未验证此账号或地域的可用性。"
		return result, nil
	}
	listing, err := authenticatedModelListing(ctx, supplier, config.BaseUrl, config.ApiKey)
	if err != nil {
		result.Warning = err.Error() + "；可选择官方预设进行测试，预设尚未验证。"
		return result, nil
	}
	if len(listing.Models) == 0 {
		result.Warning = "供应商没有返回可用模型；官方预设尚未验证此账号的可用性。"
		return result, nil
	}
	modelStoreMu.Lock()
	defer modelStoreMu.Unlock()
	// Serialize the final credential snapshot and model write with API saves.
	// The common lock order is model store, then supplier store.
	supplierStoreMu.Lock()
	defer supplierStoreMu.Unlock()
	current, err := ReadSupplierConfig(supplier)
	if err != nil || current.ApiKey != config.ApiKey || current.BaseUrl != config.BaseUrl {
		result.Warning = "API 配置在读取期间已更新，请刷新模型；未保存旧账号的结果。"
		return result, nil
	}
	saved, err = storedModels(supplier)
	if err != nil {
		return nil, errors.New("已保存模型读取失败，未修改配置")
	}
	result.Models = mergedDiscovered(supplier, listing.Models, saved, "account")
	hasAccount := false
	for _, model := range result.Models {
		hasAccount = hasAccount || model.Source == "account"
	}
	if !hasAccount {
		result.Models = mergedDiscovered(supplier, presets, saved, "official_preset")
		result.Warning = "供应商未返回适合文本测试的模型；以下官方预设尚未验证。"
		return result, nil
	}
	result.Source, result.CheckedAt = "account", time.Now().Unix()
	if listing.HasMore {
		result.Warning = "当前显示供应商本页返回的账号模型，尚未验证文本生成。"
	}
	// Preserve saved non-text models as well; they are simply absent from this picker.
	merged := append([]ModelInfo(nil), saved...)
	seen := map[string]bool{}
	for _, model := range saved {
		seen[model.ModelId] = true
	}
	for _, model := range result.Models {
		if model.Source == "account" && !seen[model.ModelId] {
			if len(merged) >= 1000 {
				result.Warning = "已保留现有模型配置；达到 1000 项上限，新模型可测试但未全部保存。"
				break
			}
			merged = append(merged, model.ModelInfo)
			seen[model.ModelId] = true
		}
	}
	dir, err := supplierDirectory(supplier, true)
	if err != nil || saveModelsToFile(filepath.Join(dir, "models.json"), merged) != nil {
		return nil, errors.New("账号模型读取成功，但模型配置未能保存，请重试")
	}
	return result, nil
}
