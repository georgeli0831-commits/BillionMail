package askai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"billionmail-core/internal/service/brokerhttp"
	openai "github.com/sashabaranov/go-openai"
)

// GenerateDraftJSON uses the selected saved model once, without streaming,
// fallback, model-list requests, settings writes or delivery operations.
func GenerateDraftJSON(ctx context.Context, supplier, model, system, input string) (string, error) {
	return generateBoundedJSON(ctx, supplier, model, system, input, 8192)
}

// GenerateShortJSON uses the same broker restrictions with a smaller output budget.
func GenerateShortJSON(ctx context.Context, supplier, model, system, input string) (string, error) {
	return generateBoundedJSON(ctx, supplier, model, system, input, 768)
}

func generateBoundedJSON(ctx context.Context, supplier, model, system, input string, maxOutput int) (string, error) {
	if !brokerhttp.Enabled() || !supplierIDPattern.MatchString(canonicalSupplier(supplier)) || !validModelID(model) || len(input) > 64<<10 || len(system) > 8000 {
		return "", errors.New("翻译模型配置无效")
	}
	config, err := ReadSupplierConfig(supplier)
	info := GetModelInfo(supplier, model)
	if err != nil || config == nil || !config.Status || config.ApiKey == "" || info == nil || !info.Status || info.MaxTokens <= 0 {
		return "", errors.New("请先启用已保存的供应商和模型")
	}
	child, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	base, err := validatedAIBase(supplier, config.BaseUrl)
	if err != nil {
		return "", errors.New("翻译模型连接不可用")
	}
	client, err := newAIClient(60 * time.Second)
	if err != nil {
		return "", errors.New("翻译模型连接不可用")
	}
	limit := info.MaxTokens
	if limit > maxOutput {
		limit = maxOutput
	}
	body := map[string]any{"model": model, "messages": []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleSystem, Content: system}, {Role: openai.ChatMessageRoleUser, Content: input}}, "stream": false}
	switch canonicalSupplier(supplier) {
	case "openai":
		body["max_completion_tokens"] = limit
	case "deepseek":
		body["max_tokens"] = limit
		body["thinking"] = map[string]string{"type": "disabled"}
		body["response_format"] = map[string]string{"type": "json_object"}
	case "qwen":
		body["max_tokens"] = limit
		body["enable_thinking"] = false
	default:
		body["max_tokens"] = limit
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return "", errors.New("翻译请求格式无效")
	}
	request, err := http.NewRequestWithContext(child, http.MethodPost, base+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return "", errors.New("翻译请求格式无效")
	}
	request.Header.Set("Authorization", "Bearer "+config.ApiKey)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	// This validated client is the existing purpose=ai broker transport. The
	// broker retains its native Claude Messages adapter; no direct fallback.
	httpResponse, err := client.Do(request)
	if err != nil {
		return "", errors.New("翻译模型调用未完成；不会自动重试")
	}
	defer httpResponse.Body.Close()
	if httpResponse.StatusCode != http.StatusOK {
		return "", errors.New("翻译模型调用未完成；不会自动重试")
	}
	raw, err = io.ReadAll(io.LimitReader(httpResponse.Body, (256<<10)+1))
	var response openai.ChatCompletionResponse
	if err != nil || len(raw) > 256<<10 || json.Unmarshal(raw, &response) != nil {
		return "", errors.New("翻译模型响应无效")
	}
	if len(response.Choices) != 1 || response.Choices[0].FinishReason != openai.FinishReasonStop || len(response.Choices[0].Message.ToolCalls) > 0 || len(response.Choices[0].Message.Content) > 128<<10 {
		return "", errors.New("翻译模型未返回完整结果；没有创建语言副本")
	}
	return response.Choices[0].Message.Content, nil
}
