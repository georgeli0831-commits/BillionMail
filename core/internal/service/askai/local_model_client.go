package askai

import (
	"billionmail-core/internal/service/brokerhttp"
	"billionmail-core/internal/service/okwhip/sourcingweb"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"
)

var newAIClient = func(timeout time.Duration) (*http.Client, error) { return brokerhttp.Client("ai", timeout) }

func officialBase(name string) string {
	return map[string]string{"openai": "https://api.openai.com/v1", "deepseek": "https://api.deepseek.com/v1", "qwen": "https://dashscope-intl.aliyuncs.com/compatible-mode/v1", "claude": "https://api.anthropic.com/v1"}[canonicalSupplier(name)]
}

func validatedAIBase(name, raw string) (string, error) {
	// The four-host contract belongs to the opt-in local broker. Existing
	// production profiles retain bounded public HTTPS custom origins. Creating
	// this validator/client performs no network request or DNS resolution.
	if !brokerhttp.Enabled() {
		if _, err := sourcingweb.NewAPIClient(raw, 30*time.Second); err != nil {
			return "", errors.New("请填写有效的公有 HTTPS API 地址")
		}
		u, _ := url.Parse(raw)
		u.Host = strings.ToLower(u.Hostname())
		if strings.Contains(u.Host, ":") {
			u.Host = "[" + u.Host + "]"
		}
		return strings.TrimRight(u.String(), "/"), nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || u.Port() != "" || strings.ContainsAny(raw, "\r\n\t\\") {
		return "", errors.New("请填写受支持的官方 HTTPS API 地址")
	}
	provider := ""
	path := strings.TrimRight(u.EscapedPath(), "/")
	switch strings.ToLower(u.Hostname()) {
	case "api.openai.com":
		if path == "/v1" {
			provider = "openai"
		}
	case "api.deepseek.com":
		if path == "" || path == "/v1" {
			provider = "deepseek"
		}
	case "api.anthropic.com":
		if path == "/v1" {
			provider = "claude"
		}
	case "dashscope.aliyuncs.com", "dashscope-intl.aliyuncs.com", "dashscope-us.aliyuncs.com":
		if path == "/compatible-mode/v1" {
			provider = "qwen"
		}
	}
	if provider == "" {
		return "", errors.New("仅支持 OpenAI、DeepSeek、千问和 Claude 官方 API 地址")
	}
	if expected := canonicalSupplier(name); officialBase(expected) != "" && expected != provider {
		return "", errors.New("供应商与 API 地址不匹配")
	}
	u.Host = strings.ToLower(u.Host)
	u.Path = path
	u.RawPath = ""
	return strings.TrimRight(u.String(), "/"), nil
}

func configuredAIClient(name, base, key string, timeout time.Duration) (*openai.Client, error) {
	base, err := validatedAIBase(name, base)
	if err != nil {
		return nil, err
	}
	client, err := newAIClient(timeout)
	if err != nil {
		return nil, errors.New("AI 连接代理不可用")
	}
	config := openai.DefaultConfig(key)
	config.BaseURL = base
	config.HTTPClient = client
	return openai.NewClientWithConfig(config), nil
}

func authenticatedModels(ctx context.Context, name, base, key string) ([]ModelInfo, error) {
	listing, err := authenticatedModelListing(ctx, name, base, key)
	return listing.Models, err
}

type modelListing struct {
	Models  []ModelInfo
	HasMore bool
}

func authenticatedModelListing(ctx context.Context, name, base, key string) (modelListing, error) {
	if !supplierIDPattern.MatchString(canonicalSupplier(name)) {
		return modelListing{}, errors.New("供应商标识无效")
	}
	base, err := validatedAIBase(name, base)
	if err != nil {
		return modelListing{}, err
	}
	if key == "" || len(key) > 8192 || strings.ContainsAny(key, "\r\n\x00") {
		return modelListing{}, errors.New("请先保存有效 API Key")
	}
	client, err := newAIClient(15 * time.Second)
	if err != nil {
		return modelListing{}, errors.New("AI 连接代理不可用")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/models", nil)
	if err != nil {
		return modelListing{}, errors.New("AI 模型请求无效")
	}
	if canonicalSupplier(name) == "claude" {
		request.Header.Set("X-Api-Key", key)
		request.Header.Set("Anthropic-Version", "2026-10-21")
	} else {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	request.Header.Set("Accept", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return modelListing{}, errors.New("AI 模型列表连接失败")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		switch response.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return modelListing{}, errors.New("账号模型读取失败：请核对 API Key、地域与模型权限")
		case http.StatusTooManyRequests:
			return modelListing{}, errors.New("账号模型读取被限流，请稍后刷新")
		default:
			return modelListing{}, errors.New("供应商暂未返回模型列表")
		}
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
	if err != nil || len(raw) > 1<<20 {
		return modelListing{}, errors.New("AI 模型列表响应无效")
	}
	var decoded struct {
		Data []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			DisplayName string `json:"display_name"`
			Lifecycle   string `json:"lifecycle"`
		} `json:"data"`
		HasMore bool `json:"has_more"`
	}
	if json.Unmarshal(raw, &decoded) != nil || decoded.Data == nil || len(decoded.Data) > 1000 {
		return modelListing{}, errors.New("AI 模型列表结构无效")
	}
	models := make([]ModelInfo, 0, len(decoded.Data))
	for _, entry := range decoded.Data {
		if !validModelID(entry.ID) {
			return modelListing{}, errors.New("AI 模型列表结构无效")
		}
		if entry.Lifecycle == "retired" {
			continue
		}
		title := entry.ID
		if validModelID(entry.Name) {
			title = entry.Name
		} else if validModelID(entry.DisplayName) {
			title = entry.DisplayName
		}
		models = append(models, ModelInfo{SupplierName: canonicalSupplier(name), ModelId: entry.ID, Title: title, MaxTokens: 8192, Capability: []string{"llm"}, Status: true})
	}
	return modelListing{Models: models, HasMore: decoded.HasMore}, nil
}

func validModelID(model string) bool {
	return len(model) > 0 && len(model) <= 200 && !strings.ContainsAny(model, "\r\n\x00") && utf8.ValidString(model)
}

type GenerateTestResult struct {
	Model      string        `json:"model"`
	Content    string        `json:"content"`
	Usage      *openai.Usage `json:"usage,omitempty"`
	ElapsedMS  int64         `json:"elapsed_ms"`
	ModelSaved bool          `json:"model_saved"`
	Warning    string        `json:"warning,omitempty"`
}

// GenerateTest is a single explicit saved-credential text probe, not research,
// a website tool, or mail delivery. The explicit HTTP probe does not retry.
func GenerateTest(ctx context.Context, supplier, model, prompt string) (*GenerateTestResult, error) {
	if !brokerhttp.Enabled() {
		return nil, errors.New("生成测试仅在本地 AI 功能模式可用")
	}
	if !validModelID(model) {
		return nil, errors.New("请填写有效模型 ID")
	}
	if prompt == "" {
		prompt = "Reply briefly with: AI connection is working. This is only a text generation test."
	}
	if !utf8.ValidString(prompt) || len(prompt) > 4000 || strings.ContainsRune(prompt, 0) {
		return nil, errors.New("测试提示词过长或格式无效")
	}
	config, err := ReadSupplierConfig(supplier)
	if err != nil || config == nil || config.ApiKey == "" {
		return nil, errors.New("请先保存该供应商的 API Key")
	}
	child, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	start := time.Now()
	response, err := generationProbe(child, supplier, config.BaseUrl, config.ApiKey, model, prompt)
	if err != nil {
		return nil, err
	}
	if len(response.Choices) != 1 || response.Choices[0].Message.Content == "" || len(response.Choices[0].Message.Content) > 64<<10 || len(response.Choices[0].Message.ToolCalls) > 0 {
		return nil, errors.New("生成测试未返回有效文本")
	}
	result := &GenerateTestResult{Model: model, Content: response.Choices[0].Message.Content, ElapsedMS: time.Since(start).Milliseconds()}
	if response.Usage.TotalTokens > 0 {
		result.Usage = &response.Usage
	}
	result.ModelSaved, err = saveTestedModel(supplier, model, config)
	if err != nil {
		result.Warning = "模型已响应，但模型配置未保存；请刷新配置后重试保存。"
	}
	return result, nil
}
