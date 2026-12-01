package email_template

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestTranslationJSONDecodeReasonsAreClosedAndRedacted(t *testing.T) {
	doc, err := ExtractTranslation(`<p>Hello 21+</p>`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, raw, reason string }{
		{"empty", "", "JSON_EMPTY"},
		{"whitespace", " \r\n\t ", "JSON_EMPTY"},
		{"syntax", `{"translations":[`, "JSON_SYNTAX"},
		{"fence", "```json\n{}\n```", "JSON_SYNTAX"},
		{"root_type", `[]`, "JSON_TYPE"},
		{"text_type", `{"translations":[{"id":"t0","text":5}]}`, "JSON_TYPE"},
		{"root_field", `{"private_key_marker":"private_value_marker","translations":[]}`, "JSON_UNKNOWN_FIELD"},
		{"item_field", `{"translations":[{"id":"t0","text":"Hello 21+","private_key_marker":"private_value_marker"}]}`, "JSON_UNKNOWN_FIELD"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value, err := doc.Apply(tc.raw)
			category, reason := translationFailureFields(translationFailureCode(err))
			if value != "" || !errors.Is(err, ErrTranslation) || category != "invalid_translation" || reason != tc.reason {
				t.Fatalf("expected closed %s; got category=%s reason=%s error=%v", tc.reason, category, reason, err)
			}
			public, _ := json.Marshal(TranslationJob{ErrorCode: category, ValidationReason: reason})
			if strings.Contains(string(public)+err.Error(), "private_") || len(translationFailureCode(err)) > 60 {
				t.Fatal("raw key/value or oversized diagnostic escaped")
			}
		})
	}
	category, reason := translationFailureFields("invalid_translation:JSON_INVALID")
	if category != "invalid_translation" || reason != "JSON_INVALID" {
		t.Fatal("legacy generic reason changed")
	}
}
