package askai

import (
	"errors"
	"io"
	"os"
	"sort"

	"billionmail-core/internal/service/brokerhttp"
)

type DraftModelChoice struct {
	Supplier string `json:"supplier_name"`
	Model    string `json:"model_id"`
	Title    string `json:"title"`
}

// DraftModelChoices reads saved local settings only. It does not synchronize
// presets, discover remote models or return any credential material.
func DraftModelChoices() ([]DraftModelChoice, error) {
	choices := []DraftModelChoice{}
	if !brokerhttp.Enabled() {
		return choices, nil
	}
	directory, err := os.Open(SUPPLIER_CONFIG_PATH)
	if os.IsNotExist(err) {
		return choices, nil
	}
	if err != nil {
		return nil, errors.New("暂时无法读取已保存模型")
	}
	defer directory.Close()
	entries, err := directory.ReadDir(201)
	if (err != nil && err != io.EOF) || len(entries) > 200 {
		return nil, errors.New("已保存模型配置超出限制")
	}
	for _, entry := range entries {
		if !entry.IsDir() || !supplierIDPattern.MatchString(entry.Name()) {
			continue
		}
		config, err := ReadSupplierConfig(entry.Name())
		if err != nil || config == nil || !config.Status || config.ApiKey == "" {
			continue
		}
		models := GetModelList(entry.Name())
		if len(models) > 200 {
			return nil, errors.New("已保存模型配置超出限制")
		}
		for _, model := range models {
			if !model.Status || model.MaxTokens <= 0 || !validModelID(model.ModelId) {
				continue
			}
			if len(choices) >= 200 {
				return nil, errors.New("已保存模型配置超出限制")
			}
			title := []rune(model.Title)
			if len(title) > 200 {
				title = title[:200]
			}
			choices = append(choices, DraftModelChoice{Supplier: entry.Name(), Model: model.ModelId, Title: string(title)})
		}
	}
	sort.Slice(choices, func(i, j int) bool {
		return choices[i].Supplier+"/"+choices[i].Model < choices[j].Supplier+"/"+choices[j].Model
	})
	return choices, nil
}
