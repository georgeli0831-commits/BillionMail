package askai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	openai "github.com/sashabaranov/go-openai"
)

// The installed SDK does not expose the vendors' top-level non-thinking
// switches. Keep this short explicit probe on the same validated HTTP broker,
// endpoint, token cap and response types as normal generation, with no tools,
// retries or provider-specific URLs supplied by the caller.
func generationProbe(ctx context.Context, supplier, base, key, model, prompt string) (openai.ChatCompletionResponse, error) {
	var result openai.ChatCompletionResponse
	base, err := validatedAIBase(supplier, base)
	if err != nil {
		return result, err
	}
	client, err := newAIClient(60 * time.Second)
	if err != nil {
		return result, errors.New("AI 连接代理不可用")
	}
	body := map[string]any{"model": model, "stream": false,
		"messages": []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: prompt}}}
	switch canonicalSupplier(supplier) {
	case "openai":
		body["max_completion_tokens"] = 256
	case "deepseek":
		body["max_tokens"] = 256
		body["thinking"] = map[string]string{"type": "disabled"}
	case "qwen":
		body["max_tokens"] = 256
		body["enable_thinking"] = false
	default:
		body["max_tokens"] = 256
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return result, errors.New("测试请求无效")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return result, errors.New("测试请求无效")
	}
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return result, errors.New("生成测试连接失败，请检查 API 配置后重试")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		switch response.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return result, errors.New("生成测试未通过：请核对 API Key、模型权限与地域")
		case http.StatusTooManyRequests:
			return result, errors.New("生成测试被限流或额度不足，请检查供应商控制台")
		default:
			return result, errors.New("生成测试失败，请核对模型与供应商服务状态")
		}
	}
	raw, err = io.ReadAll(io.LimitReader(response.Body, (256<<10)+1))
	if err != nil || len(raw) > 256<<10 || json.Unmarshal(raw, &result) != nil {
		return result, errors.New("生成测试响应无效或超限")
	}
	return result, nil
}
