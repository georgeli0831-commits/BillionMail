package email_template

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"strings"
	"unicode"

	"billionmail-core/internal/service/askai"
)

// ProbeTranslation supplies a fixed document directly to the production
// extraction, literal protection, translation and restoration steps. It never
// opens a template, initializes the store or creates a translation job.
func ProbeTranslation(ctx context.Context, model string) bool {
	return probeTranslation(ctx, model, askai.GenerateShortJSON)
}

func probeTranslation(ctx context.Context, model string, generate translationModel) bool {
	doc, err := ExtractTranslation("<html><body><p>We have 12 sample boxes.</p></body></html>")
	if err != nil || ctx.Err() != nil {
		return false
	}
	masked, err := protectTranslation(doc, rand.Reader)
	if err != nil {
		return false
	}
	payload, err := json.Marshal(struct {
		Source string            `json:"source_language"`
		Target string            `json:"target_language"`
		Texts  []TranslationText `json:"texts"`
	}{"en", "zh", masked.texts})
	if err != nil {
		return false
	}
	result, err := generate(ctx, "deepseek", model, translationSystem, string(payload))
	if err != nil {
		return false
	}
	raw, err := masked.restore(result)
	if err != nil {
		return false
	}
	html, err := doc.Apply(raw)
	return err == nil && strings.HasPrefix(html, "<html><body><p>") &&
		strings.HasSuffix(html, "</p></body></html>") && strings.Count(html, "12") == 1 &&
		!strings.Contains(html, translationLiteralStem) && strings.IndexFunc(html, func(r rune) bool { return unicode.Is(unicode.Han, r) }) >= 0
}
