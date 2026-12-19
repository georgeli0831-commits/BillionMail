package askai

import (
	"context"
	"regexp"
	"time"

	"billionmail-core/internal/service/brokerhttp"
	openai "github.com/sashabaranov/go-openai"
)

// Only an already configured, enabled DeepSeek profile may be used. No
// discovery, test-and-save, conversation, template or draft store is involved.
func syntheticDeepSeekConfig(model string) *Supplier {
	if !brokerhttp.Enabled() || !validModelID(model) {
		return nil
	}
	s, err := ReadSupplierConfig("deepseek")
	if err != nil || s == nil || !s.Status || s.ApiKey == "" || len(s.ApiKey) > 8192 {
		return nil
	}
	if _, err = validatedAIBase("deepseek", s.BaseUrl); err != nil {
		return nil
	}
	info := GetModelInfo("deepseek", model)
	if info == nil || !info.Status || info.MaxTokens <= 0 {
		return nil
	}
	return s
}

// SyntheticDeepSeekReady validates the saved profile and the broker without
// making a request, including when a non-askai probe is first in the suite.
func SyntheticDeepSeekReady(model string) bool {
	if syntheticDeepSeekConfig(model) == nil {
		return false
	}
	_, err := newAIClient(30 * time.Second)
	return err == nil
}

const syntheticHTMLPrompt = `Write a tiny HTML email document with only html, body and p tags, no attributes. Use exactly one paragraph with the exact text "Sample catalogue ready." Include the period. No CSS, links, tools, explanations or Markdown.`

var syntheticHTML = regexp.MustCompile(`(?i)^(?:<!doctype html>\s*)?<html>\s*<body>\s*<p>\s*Sample catalogue ready\.\s*</p>\s*</body>\s*</html>$`)

// ProbeHTMLTemplate exercises the one-request generation client and the same
// final-document recovery used for drafts, without creating a chat or files.
func ProbeHTMLTemplate(ctx context.Context, model string) bool {
	s := syntheticDeepSeekConfig(model)
	if ctx.Err() != nil || s == nil {
		return false
	}
	out, err := generationProbe(ctx, "deepseek", s.BaseUrl, s.ApiKey, model, syntheticHTMLPrompt)
	if err != nil || len(out.Choices) != 1 {
		return false
	}
	choice := out.Choices[0]
	return choice.FinishReason == openai.FinishReasonStop && len(choice.Message.ToolCalls) == 0 &&
		syntheticHTML.MatchString(completeHTMLDocument(choice.Message.Content))
}
