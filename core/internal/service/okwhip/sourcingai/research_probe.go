package sourcingai

import (
	"context"
	"strings"
	"time"

	"billionmail-core/internal/service/okwhip/sourcingweb"
)

// ProbeDeepSeekResearch makes at most one model call. It never loads a
// company, reads a webpage, persists a run, or returns provider text. Callers
// must check the owner's authorization and explicit opt-in before invoking it.
func ProbeDeepSeekResearch(ctx context.Context, modelID string) (ok bool, code string) {
	if !ResearchEnabled() || ValidateConfig() != nil {
		return false, safeCode(ErrDisabled)
	}
	config, err := readModel("deepseek", modelID)
	if err != nil {
		return false, safeCode(err)
	}
	return probeResearch(ctx, config, callModel)
}

func probeResearch(ctx context.Context, config modelConfig, call func(context.Context, modelConfig, modelRequest) (modelResponse, error)) (bool, string) {
	if err := ctx.Err(); err != nil {
		return false, safeCode(err)
	}
	if !strings.EqualFold(config.Supplier, "deepseek") {
		return false, safeCode(ErrNotConfigured)
	}
	page := sourcingweb.Page{
		SourceURL:   "https://sample-cafe.invalid/menu",
		Text:        "We run a cafe. We serve apricot muffins.",
		RetrievedAt: time.Now().Unix(),
	}
	config.MaxOutput = min(config.MaxOutput, 512)
	req, pages, err := fitPrompt(config, "Sample Cafe", []sourcingweb.Page{page}, Budget{MaxTokens: 4096})
	if err != nil {
		return false, safeCode(err)
	}
	reply, err := call(ctx, config, req)
	if ctx.Err() != nil {
		return false, safeCode(ctx.Err())
	}
	if err != nil {
		return false, safeCode(err)
	}
	if !accountedUsage(reply, req.reservation(), req.MaxOutput) {
		return false, safeCode(ErrUsage)
	}
	out, err := req.validate(reply.Content, pages, "", "sample-cafe.invalid")
	if err != nil {
		return false, safeCode(err)
	}
	if len(out.Warnings) != 0 {
		return false, modelOutputPartial
	}
	for _, item := range out.Findings {
		if (item.Field == "company_type" && item.Value == "cafe") ||
			(item.Field == "products" && strings.Contains(strings.ToLower(item.Value), "muffins")) {
			return true, ""
		}
	}
	return false, modelNoUsableFindings
}
