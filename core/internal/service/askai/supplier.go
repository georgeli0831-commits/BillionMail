package askai

import (
	"billionmail-core/internal/service/public"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/gogf/gf/v2/frame/g"
)

const (
	SUPPLIER_CONFIG_PATH   = "../conf/supplier"
	SUPPLIER_TEMPLATE_PATH = SUPPLIER_CONFIG_PATH + "/template"
)

type Supplier struct {
	SupplierTitle   string `json:"supplierTitle"`
	SupplierName    string `json:"supplierName"`
	BaseUrl         string `json:"baseUrl"`
	BaseUrlExample  string `json:"baseUrlExample"`
	IsUseUrlExample bool   `json:"isUseUrlExample"`
	ApiKey          string `json:"apiKey,omitempty"`
	HasApiKey       bool   `json:"hasApiKey"`
	Home            string `json:"home"`
	Help            string `json:"help"`
	Status          bool   `json:"status"`
	Sort            int    `json:"sort"`
	Icon            string `json:"icon"`
}

type ModelInfo struct {
	Title        string   `json:"title"`
	SupplierName string   `json:"supplierName"`
	ModelId      string   `json:"modelId"`
	MaxTokens    int      `json:"max_tokens"`
	Capability   []string `json:"capability"`
	Status       bool     `json:"status"`
}

var IsSyncTemplateToConfig = false

// SyncTemplateToConfig copies the template files from the SUPPLIER_TEMPLATE_PATH to the SUPPLIER_CONFIG_PATH.
func SyncTemplateToConfig() {
	if IsSyncTemplateToConfig {
		return
	}
	if !public.FileExists(SUPPLIER_TEMPLATE_PATH) {
		g.Log().Error(context.Background(), "Supplier template path does not exist: "+SUPPLIER_TEMPLATE_PATH, public.GetCwdPath())
		return
	}

	supplierTemplates, err := os.ReadDir(SUPPLIER_TEMPLATE_PATH)

	if err != nil {
		return
	}

	for _, supplier := range supplierTemplates {
		supplierName := supplier.Name()
		if supplierName == "" {
			continue
		}

		dstSupplierPath := SUPPLIER_CONFIG_PATH + "/" + supplierName
		if !public.FileExists(dstSupplierPath) {
			os.MkdirAll(dstSupplierPath, os.ModePerm)
		}

		srcConfigFile := SUPPLIER_TEMPLATE_PATH + "/" + supplierName + "/config.json"
		dstConfigFile := dstSupplierPath + "/config.json"
		if !public.FileExists(dstConfigFile) {
			fBody, err := os.ReadFile(srcConfigFile)
			if err != nil {
				continue
			}
			os.WriteFile(dstConfigFile, fBody, os.ModePerm)
		}

		srcModelsFile := SUPPLIER_TEMPLATE_PATH + "/" + supplierName + "/models.json"
		dstModelsFile := dstSupplierPath + "/models.json"
		if !public.FileExists(dstModelsFile) {
			fBody, err := os.ReadFile(srcModelsFile)
			if err != nil {
				continue
			}
			os.WriteFile(dstModelsFile, fBody, os.ModePerm)
		}

		srcEmbeddingFile := SUPPLIER_TEMPLATE_PATH + "/" + supplierName + "/embedding.json"
		dstEmbeddingFile := dstSupplierPath + "/embedding.json"
		if !public.FileExists(dstEmbeddingFile) {
			fBody, err := os.ReadFile(srcEmbeddingFile)
			if err != nil {
				continue
			}
			os.WriteFile(dstEmbeddingFile, fBody, os.ModePerm)
		}
	}

	IsSyncTemplateToConfig = true

}

func Status() bool {
	return len(Models("")) > 0 // Ensure models are loaded to check their status
}

// List retrieves a list of suppliers from the configuration directory.
// It reads the supplier configuration files and returns a slice of Supplier structs.
func List() []Supplier {
	names := map[string]bool{"openai": true, "deepseek": true, "qwen": true, "claude": true}
	entries, _ := os.ReadDir(SUPPLIER_CONFIG_PATH)
	for _, entry := range entries {
		if entry.IsDir() && entry.Name() != "template" {
			names[canonicalSupplier(entry.Name())] = true
		}
	}
	result := make([]Supplier, 0, len(names))
	for name := range names {
		config, err := supplierMetadata(name)
		if err == nil {
			result = append(result, *config)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Sort == result[j].Sort {
			return result[i].SupplierName < result[j].SupplierName
		}
		return result[i].Sort < result[j].Sort
	})
	return result
}

// Models retrieves the list of models for a given supplier from the models.json file.
// It reads the file, unmarshals the JSON content into a slice of ModelInfo structs, and returns it.
// If the file does not exist or an error occurs, it returns an empty slice.
func GetModelList(supplierName string) []ModelInfo {
	dir, pathErr := supplierDirectory(supplierName, false)
	if pathErr != nil {
		return nil
	}
	modelsFile := filepath.Join(dir, "models.json")

	Models := make([]ModelInfo, 0)
	if !public.FileExists(modelsFile) {
		return Models
	}

	supplierConfig, err := ReadSupplierConfig(supplierName)
	if err != nil {
		return Models
	}

	isActive := supplierConfig.Status && supplierConfig.ApiKey != "" && supplierConfig.BaseUrl != ""
	// if supplierConfig.Status == false || supplierConfig.ApiKey == "" || supplierConfig.BaseUrl == "" {
	// 	return Models // If the supplier is not active or missing API key/base URL, return empty models
	// }

	fBody, err := privateRegularRead(modelsFile, 1<<20, false)
	if err != nil {
		return Models
	}

	err = json.Unmarshal(fBody, &Models)
	if err != nil {
		return Models
	}

	for i := 0; i < len(Models); i++ {
		Models[i].SupplierName = canonicalSupplier(supplierName)
		if Models[i].Title == "" {
			Models[i].Title = fmt.Sprintf("%s/%s", supplierName, Models[i].ModelId)
		}
		if Models[i].MaxTokens == 0 {
			Models[i].MaxTokens = 8192 // Default max tokens if not specified
		}

		if !isActive {
			Models[i].Status = false
		}
	}

	return Models
}

// GetModelInfo retrieves a specific model's information by its ID from the supplier's model list.
// It iterates through the models and returns the one that matches the provided modelId.
func GetModelInfo(supplierName string, modelId string) *ModelInfo {
	models := GetModelList(supplierName)
	for _, model := range models {
		if model.ModelId == modelId {
			return &model
		}
	}
	return nil
}

// saveModelsToFile saves the provided models to the specified file in JSON format.
// It marshals the models slice into JSON with indentation for readability.
func saveModelsToFile(modelsFile string, models []ModelInfo) error {
	fBody, err := json.MarshalIndent(models, "", "  ")
	if err != nil {
		return err
	}
	if len(models) > 1000 || len(fBody) > 1<<20 {
		return errors.New("模型配置超过保存上限，原配置已保留")
	}

	err = writePrivateAIFile(modelsFile, fBody)
	if err != nil {
		return err
	}

	return nil
}

// SaveModelInfo saves or updates a model's information in the supplier's models.json file.
// If the model already exists, it updates the existing entry; otherwise, it appends the new model.
// It reads the existing models, modifies or adds the new model, and writes the updated list.
func SaveModelInfo(supplierName string, modelId string, modelInfo ModelInfo) error {
	modelStoreMu.Lock()
	defer modelStoreMu.Unlock()
	if !validModelID(modelId) {
		return errors.New("模型 ID 无效")
	}
	dir, err := supplierDirectory(supplierName, true)
	if err != nil {
		return errLocalSecret
	}
	modelInfo.SupplierName = canonicalSupplier(supplierName)
	modelsFile := filepath.Join(dir, "models.json")

	// Read existing models
	existingModels, readErr := storedModels(supplierName)
	if readErr != nil {
		return readErr
	}

	// Update or add the model
	for i, model := range existingModels {
		if model.ModelId == modelId {
			existingModels[i] = modelInfo
			return saveModelsToFile(modelsFile, existingModels)
		}
	}

	// If not found, append the new model
	if len(existingModels) >= 1000 {
		return errors.New("模型配置达到 1000 项上限")
	}
	existingModels = append(existingModels, modelInfo)
	return saveModelsToFile(modelsFile, existingModels)
}

// GetCloudModels fetches the list of models from the supplier's API and saves them to the models.json file.
// It constructs the API URL using the supplier's base URL and sends a GET request with the API key.
// It processes the response to extract model information and saves it in the models.json file.
func GetCloudModels(supplierName string) {
	config, err := ReadSupplierConfig(supplierName)
	if err != nil || config == nil {
		return
	}
	models, err := authenticatedModels(context.Background(), supplierName, config.BaseUrl, config.ApiKey)
	if err != nil {
		return
	}
	for _, model := range models {
		_ = SaveModelInfo(supplierName, model.ModelId, model)
	}
}

// Models retrieves a list of models for a specific supplier or all suppliers if no name is provided.
// It checks the status of each model and returns only those that are active if no supplier name is specified.
func Models(supplierName string) []ModelInfo {
	supplierList := make([]string, 0)
	if supplierName != "" {
		supplierList = append(supplierList, supplierName)
	} else {
		// If no supplier name is provided, list all suppliers
		supplierDirList, err := os.ReadDir(SUPPLIER_CONFIG_PATH)
		if err != nil {
			return nil
		}
		for _, supplier := range supplierDirList {
			if !supplier.IsDir() || supplier.Name() == "template" {
				continue
			}
			supplierList = append(supplierList, supplier.Name())
		}
	}
	// Filter models by status
	isCheckStatus := false
	if supplierName == "" {
		isCheckStatus = true
	}

	models := make([]ModelInfo, 0)
	for _, supplier := range supplierList {
		supplierModels := GetModelList(supplier)
		models = append(models, supplierModels...)
	}

	if isCheckStatus {
		modelList := make([]ModelInfo, 0)
		for i := 0; i < len(models); i++ {
			if models[i].Status {
				modelList = append(modelList, models[i])
			}
		}
		return modelList
	}

	return models
}

// AddModel adds a new model to the specified supplier's models.json file.
// It creates a ModelInfo struct with the provided details and saves it using SaveModelInfo.
// If the model already exists, it updates the existing entry with the new information.
func AddModel(supplierName string, title string, modelId string, max_tokens int, capability []string) error {
	modelInfo := ModelInfo{
		Title:        title,
		SupplierName: supplierName,
		ModelId:      modelId,
		MaxTokens:    max_tokens,
		Capability:   capability,
		Status:       true,
	}

	return SaveModelInfo(supplierName, modelId, modelInfo)
}

// RemoveModel removes a model from the specified supplier's models.json file.
// It reads the existing models, finds the model with the specified modelId, and removes it.
// If the model is found and removed, it saves the updated list back to the file.
func RemoveModel(supplierName string, modelId string) error {
	modelStoreMu.Lock()
	defer modelStoreMu.Unlock()
	dir, pathErr := supplierDirectory(supplierName, false)
	if pathErr != nil {
		return pathErr
	}
	modelsFile := filepath.Join(dir, "models.json")

	// Read existing models
	existingModels, readErr := storedModels(supplierName)
	if readErr != nil {
		return readErr
	}

	// Remove the model
	for i, model := range existingModels {
		if model.ModelId == modelId {
			existingModels = append(existingModels[:i], existingModels[i+1:]...)
			return saveModelsToFile(modelsFile, existingModels)
		}
	}

	return nil // Model not found, nothing to remove
}

// SaveSupplierConfig saves the supplier configuration to a JSON file.
// It creates the necessary directory structure if it doesn't exist and writes the configuration to config.json.
func SaveSupplierConfig(supplierName string, supplierConfig Supplier) error {
	return writeSupplierDisk(supplierName, supplierConfig)
}

// ReadSupplierConfig is internal: it decrypts only for approved provider calls.
func ReadSupplierConfig(supplierName string) (*Supplier, error) {
	return readDecryptedSupplier(supplierName)
}

func SetSupplierConfig(supplierName, baseUrl, apiKey string) error {
	config, err := supplierMetadata(supplierName)
	if err != nil {
		return errors.New("供应商配置不可用")
	}
	config.BaseUrl = baseUrl
	config.ApiKey = apiKey
	return SaveSupplierConfig(supplierName, *config)
}

// Testing performs one explicit authenticated, bounded /models request. Reads
// and saves never invoke it. A 404 is not credential validation success.
func Testing(supplierName, baseUrl, apiKey string) error {
	if apiKey == "" {
		config, err := ReadSupplierConfig(supplierName)
		if err != nil || config == nil {
			return errors.New("请先保存该供应商的 API Key")
		}
		apiKey = config.ApiKey
		if baseUrl == "" {
			baseUrl = config.BaseUrl
		}
		if baseUrl != config.BaseUrl {
			return errors.New("请先保存新的 API 地址与 Key")
		}
	}
	_, err := authenticatedModels(context.Background(), supplierName, baseUrl, apiKey)
	return err
}

func GetSupplierConfig(supplierName string) (*Supplier, error) { return supplierMetadata(supplierName) }

// SetSupplierStatus updates the status of a supplier in its configuration file.
// It reads the existing configuration, modifies the status, and saves it back to the file.
func SetSupplierStatus(supplierName string, status bool) error {
	supplierConfig, err := ReadSupplierConfig(supplierName)
	if err != nil {
		return errors.New("supplier configuration not found")
	}
	if supplierConfig.ApiKey == "" || supplierConfig.BaseUrl == "" {
		return errors.New("supplier configuration is incomplete, cannot set status")
	}
	supplierConfig.Status = status

	return SaveSupplierConfig(supplierName, *supplierConfig)
}

// SetModelStatus updates the status of a specific model in the supplier's models.json file.
// It reads the existing models, modifies the status of the specified model, and saves the updated list back to the file.
// If the model is not found, it returns an error indicating that the model does not exist
func SetModelStatus(supplierName string, modelId string, status bool) error {
	modelStoreMu.Lock()
	defer modelStoreMu.Unlock()
	dir, pathErr := supplierDirectory(supplierName, false)
	if pathErr != nil {
		return pathErr
	}
	modelsFile := filepath.Join(dir, "models.json")

	// Read existing models
	existingModels, readErr := storedModels(supplierName)
	if readErr != nil {
		return readErr
	}

	// Update the model status
	for i, model := range existingModels {
		if model.ModelId == modelId {
			existingModels[i].Status = status
			return saveModelsToFile(modelsFile, existingModels)
		}
	}

	return errors.New("model not found")
}

// AddSupplier creates a new supplier configuration file with the provided details.
// It checks if a supplier with the same name already exists, and if not, it creates a new Supplier struct
func AddSupplier(supplierTitle string, supplierName string, baseUrl string, apiKey string) error {
	supplierPath := SUPPLIER_CONFIG_PATH + "/" + supplierName
	if public.FileExists(supplierPath) {
		return errors.New("supplier already exists")
	}

	supplier := Supplier{
		SupplierTitle:   supplierTitle,
		SupplierName:    supplierName,
		BaseUrl:         baseUrl,
		BaseUrlExample:  baseUrl,
		IsUseUrlExample: false,
		ApiKey:          apiKey,
		Home:            "",
		Help:            "",
		Status:          true,
		Sort:            100, // Default sort order, can be changed later
		Icon:            "",  // Default icon, can be set later
	}

	return SaveSupplierConfig(supplierName, supplier)
}

// RemoveSupplier deletes a supplier's configuration directory and all its contents.
// It checks if the supplier exists, and if so, it removes the directory and its files
// If the supplier does not exist, it returns an error indicating that the supplier cannot be found.
// This function is useful for cleaning up unused suppliers from the configuration.
func RemoveSupplier(supplierName string) error {
	if officialBase(supplierName) != "" {
		return errors.New("不能删除内置供应商")
	}
	dir, err := supplierDirectory(supplierName, false)
	if err != nil {
		return errors.New("供应商配置不可用")
	}
	return os.RemoveAll(dir)
}

// SetModelTitle updates the title of a model in the supplier's models.json file.
// It reads the existing models, modifies the title of the specified model, and saves the updated list back to the file.
// If the model is not found, it returns an error indicating that the model does not exist.
func SetModelTitle(supplierName string, modelId string, title string) error {
	modelStoreMu.Lock()
	defer modelStoreMu.Unlock()
	dir, pathErr := supplierDirectory(supplierName, false)
	if pathErr != nil {
		return pathErr
	}
	modelsFile := filepath.Join(dir, "models.json")
	if !public.FileExists(modelsFile) {
		return errors.New("models file does not exist for supplier: " + supplierName)
	}

	// Read existing models
	existingModels, readErr := storedModels(supplierName)
	if readErr != nil {
		return readErr
	}

	// Update the model title
	for i, model := range existingModels {
		if model.ModelId == modelId {
			existingModels[i].Title = title
			return saveModelsToFile(modelsFile, existingModels)
		}
	}

	return errors.New("model not found")
}

// SetModelCapability updates the capability of a specific model in the supplier's models.json file.
// It reads the existing models, modifies the capability of the specified model, and saves the updated list back to the file.
// If the model is not found, it returns an error indicating that the model does not exist.
func SetModelCapability(supplierName string, modelId string, capability []string) error {
	modelStoreMu.Lock()
	defer modelStoreMu.Unlock()
	dir, pathErr := supplierDirectory(supplierName, false)
	if pathErr != nil {
		return pathErr
	}
	modelsFile := filepath.Join(dir, "models.json")
	if !public.FileExists(modelsFile) {
		return errors.New("models file does not exist for supplier: " + supplierName)
	}

	// Read existing models
	existingModels, readErr := storedModels(supplierName)
	if readErr != nil {
		return readErr
	}

	// Update the model capability
	for i, model := range existingModels {
		if model.ModelId == modelId {
			existingModels[i].Capability = capability
			return saveModelsToFile(modelsFile, existingModels)
		}
	}

	return errors.New("model not found")
}

// ModifyModel updates the title, maxTokens, and capability of a specific model in the supplier's models.json file.
// It reads the existing models, modifies the specified model's details, and saves the updated list back to the file.
// If the model is not found, it returns an error indicating that the model does not exist.
// This function is useful for updating model configurations without needing to remove and re-add the model.
func ModifyModel(supplierName string, modelId string, maxTokens int, capability []string, title string) error {
	modelStoreMu.Lock()
	defer modelStoreMu.Unlock()
	dir, pathErr := supplierDirectory(supplierName, false)
	if pathErr != nil {
		return pathErr
	}
	modelsFile := filepath.Join(dir, "models.json")
	if !public.FileExists(modelsFile) {
		return errors.New("models file does not exist for supplier: " + supplierName)
	}
	// Read existing models
	existingModels, readErr := storedModels(supplierName)
	if readErr != nil {
		return readErr
	}

	// Update or add the model
	for i, model := range existingModels {
		if model.ModelId == modelId {
			existingModels[i].Title = title
			existingModels[i].MaxTokens = maxTokens
			existingModels[i].Capability = capability
			return saveModelsToFile(modelsFile, existingModels)
		}
	}

	return errors.New("model not found")
}
