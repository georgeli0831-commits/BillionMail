package email_template

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestTranslationValidationReasonsKeepStrictGatesAndHideContent(t *testing.T) {
	doc, _ := ExtractTranslation(`<p>Food 21+</p><p>Hello</p>`)
	items := func(first, second string) string {
		return translationOutput([]TranslationText{{ID: "t0", Text: first}, {ID: "t1", Text: second}})
	}
	for _, item := range []struct{ reason, raw string }{
		{"OUTPUT_LIMIT", strings.Repeat("x", (128<<10)+1)},
		{"JSON_INVALID", "```json\n" + items("Food 21+", "Hello") + "\n```"},
		{"JSON_TRAILING", items("Food 21+", "Hello") + `{}`},
		{"TEXT_COUNT", `{"translations":[]}`},
		{"TEXT_ID_DUPLICATE", translationOutput([]TranslationText{{ID: "t0", Text: "Food 21+"}, {ID: "t0", Text: "Hello"}})},
		{"TEXT_ID_MISSING", translationOutput([]TranslationText{{ID: "t0", Text: "Food 21+"}, {ID: "unknown", Text: "Hello"}})},
		{"TEXT_INVALID", items("Food 21+", "")},
		{"NATIVE_ACTION", items("Food 21+", "{{.SyntheticSecret}}")},
		{"PROTECTED_COUNT", items("Food", "Hello")},
		{"PROTECTED_VALUE", items("Food 18+", "Hello")},
	} {
		t.Run(item.reason, func(t *testing.T) {
			_, err := doc.Apply(item.raw)
			if !errors.Is(err, ErrTranslation) {
				t.Fatal("strict validator did not retain ErrTranslation compatibility")
			}
			code := translationFailureCode(err)
			category, reason := translationFailureFields(code)
			if category != "invalid_translation" || reason != item.reason || len(code) > 60 || err.Error() != ErrTranslation.Error() {
				t.Fatal("unsafe or incorrect closed validation diagnostic", category, reason)
			}
		})
	}
	if _, err := doc.Apply(items("中文 21+", "你好")); err != nil {
		t.Fatal("closed diagnostics must not reject valid translated content", err)
	}
	category, reason := translationFailureFields("invalid_translation")
	if category != "invalid_translation" || reason != "" {
		t.Fatal("legacy failed job changed")
	}
	category, reason = translationFailureFields("invalid_translation:synthetic_private_value")
	public, _ := json.Marshal(TranslationJob{ErrorCode: category, ValidationReason: reason})
	if reason != "UNKNOWN" || strings.Contains(string(public), "synthetic_private_value") {
		t.Fatal("unrecognized persisted diagnostic escaped into the response")
	}
}

func TestTranslationValidationMergedOutputBoundsAndNativeBoundary(t *testing.T) {
	doc, err := ExtractTranslation("<!--" + strings.Repeat("x", 250000) + "-->" + strings.Repeat("<p>Hello</p>", 6))
	if err != nil {
		t.Fatal(err)
	}
	items := doc.Texts()
	for i := range items {
		items[i].Text = strings.Repeat("'", 10000)
	}
	if _, err := doc.Apply(translationOutput(items)); translationFailureCode(err) != "invalid_translation:RESULT_LIMIT" {
		t.Fatal("escaped merged output did not retain its size gate")
	}
	doc, _ = ExtractTranslation(`<p>Hello{{printf "%s" .Name}}</p>`)
	items = doc.Texts()
	items[0].Text = "Bonjour{"
	if _, err := doc.Apply(translationOutput(items)); translationFailureCode(err) != "invalid_translation:NATIVE_ACTION_CHANGED" {
		t.Fatal("joining a new native action at the original boundary was accepted")
	}
}
