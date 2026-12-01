package email_template

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"strings"
	"testing"
	"unicode/utf8"
)

// Frozen reference: exact 81fa1ee6951c0b7c20539efa0ea5b58c56f34714 Apply.
// Only the receiver method name is changed. Diagnostics may differ; all
// acceptance/rejection and every successfully merged byte must stay identical.
func (doc *TranslationDocument) apply81faReference(raw string) (string, error) {
	if len(raw) > 128<<10 || !utf8.ValidString(raw) {
		return "", translationInvalid("OUTPUT_LIMIT")
	}
	var output struct {
		Translations []TranslationText `json:"translations"`
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&output) != nil {
		return "", translationInvalid("JSON_INVALID")
	}
	if len(output.Translations) != len(doc.spans) {
		return "", translationInvalid("TEXT_COUNT")
	}
	var extra interface{}
	if decoder.Decode(&extra) != io.EOF {
		return "", translationInvalid("JSON_TRAILING")
	}
	values := map[string]string{}
	for _, item := range output.Translations {
		if _, duplicate := values[item.ID]; duplicate {
			return "", translationInvalid("TEXT_ID_DUPLICATE")
		}
		if !utf8.ValidString(item.Text) || strings.TrimSpace(item.Text) == "" || len(item.Text) > 24000 || strings.ContainsRune(item.Text, 0) {
			return "", translationInvalid("TEXT_INVALID")
		}
		if strings.Contains(item.Text, "{{") || strings.Contains(item.Text, "}}") {
			return "", translationInvalid("NATIVE_ACTION")
		}
		values[item.ID] = item.Text
	}
	var result strings.Builder
	offset := 0
	for _, span := range doc.spans {
		value, found := values[span.text.ID]
		if !found {
			return "", translationInvalid("TEXT_ID_MISSING")
		}
		before, after := protectedParts(span.text.Text), protectedParts(value)
		if len(before) != len(after) {
			return "", translationInvalid("PROTECTED_COUNT")
		}
		for i := range before {
			if before[i] != after[i] {
				return "", translationInvalid("PROTECTED_VALUE")
			}
		}
		result.WriteString(doc.source[offset:span.start])
		result.WriteString(html.EscapeString(value))
		offset = span.end
	}
	result.WriteString(doc.source[offset:])
	if result.Len() > 512<<10 {
		return "", translationInvalid("RESULT_LIMIT")
	}
	beforeActions, _ := nativeTemplateRanges(doc.source)
	afterActions, err := nativeTemplateRanges(result.String())
	if err != nil || len(beforeActions) != len(afterActions) {
		return "", translationInvalid("NATIVE_ACTION_CHANGED")
	}
	for i, part := range beforeActions {
		if doc.source[part.start:part.end] != result.String()[afterActions[i].start:afterActions[i].end] {
			return "", translationInvalid("NATIVE_ACTION_CHANGED")
		}
	}
	return result.String(), nil
}

func TestTranslationJSONDiagnosticsKeep81faAcceptancePredicate(t *testing.T) {
	sources := []string{`<p>Hello 21+</p>`, `<img src="https://assets.example.com/a.png" alt="Hello 21+"><p>Hello {{.Name}} 580 g</p>`, `<p>Hello 21+</p><p>Contact test@example.com</p>`, `<p>Hello{{printf "%s" .Name}}</p>`}
	values := []string{"Hello 21+", "您好 21+", "Hello 18+", "", " ", "Hello {{.secret}}", "<script>private</script>", "Contact test@example.com", "Hello{", "Hello 580 g", strings.Repeat("x", 24001), "private\x00marker"}
	count := 0
	for _, source := range sources {
		doc, err := ExtractTranslation(source)
		if err != nil {
			t.Fatal(err)
		}
		compare := func(raw string) {
			t.Helper()
			got, newErr := doc.Apply(raw)
			want, oldErr := doc.apply81faReference(raw)
			count++
			if (newErr == nil) != (oldErr == nil) || got != want {
				t.Fatalf("predicate/HTML mismatch at case %d", count)
			}
		}
		for _, raw := range []string{"", " \n\t", "null", "[]", "1", "true", `"x"`, `{}`, `{"translations":null}`, `{"translations":[]}`, `{"translations":[`, `{"private":1}`, `{"translations":[{"id":1,"text":"Hello"}]}`} {
			compare(raw)
		}
		items := doc.Texts()
		compare(translationOutput(items))
		compare(translationOutput(items) + `{}`)
		compare("```json\n" + translationOutput(items) + "\n```")
		for _, first := range values {
			for _, second := range values {
				changed := append([]TranslationText(nil), items...)
				for i := range changed {
					if i%2 == 0 {
						changed[i].Text = first
					} else {
						changed[i].Text = second
					}
				}
				for _, ids := range []string{"original", "duplicate", "missing"} {
					altered := append([]TranslationText(nil), changed...)
					for i := range altered {
						if ids == "duplicate" {
							altered[i].ID = "t0"
						} else if ids == "missing" {
							altered[i].ID = fmt.Sprintf("unknown%d", i)
						}
					}
					raw := translationOutput(altered)
					compare(raw)
					compare(strings.TrimSuffix(raw, "}") + `,"private_key_marker":"private_value_marker"}`)
				}
			}
		}
	}
	t.Logf("81fa predicate and merged HTML equivalence cases=%d", count)
}
