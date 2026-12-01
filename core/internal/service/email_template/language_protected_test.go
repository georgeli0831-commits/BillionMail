package email_template

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

func protectedFixture(t *testing.T, source string) *protectedTranslation {
	t.Helper()
	doc, err := ExtractTranslation(source)
	if err != nil {
		t.Fatal(err)
	}
	masked, err := protectTranslation(doc, bytes.NewReader(bytes.Repeat([]byte{1}, 128)))
	if err != nil {
		t.Fatal(err)
	}
	return masked
}

func applyProtected(masked *protectedTranslation, items []TranslationText) (string, error) {
	raw, err := masked.restore(translationOutput(items))
	if err != nil {
		return "", err
	}
	return masked.document.Apply(raw)
}

func TestProtectedTranslationMasksExactRegexRangesAndRestoresPerOccurrence(t *testing.T) {
	source := `<p>Hello 21+ and 21+. Contact support@example.com or +1 555-0100; see https://example.com/x?q=2,</p><p>Pack 580 g; E942.</p>`
	masked := protectedFixture(t, source)
	seen := map[string]bool{}
	for i, original := range masked.document.Texts() {
		parts := protectedParts(original.Text)
		if len(parts) != len(masked.parts[original.ID]) {
			t.Fatal("did not use exact existing regex matches")
		}
		for n, part := range parts {
			literal := masked.parts[original.ID][n]
			if literal.value != part || seen[literal.token] || len(protectedParts(literal.token)) != 0 || strings.Contains(masked.texts[i].Text, part) {
				t.Fatal("literal changed, token collided, or protected value escaped into model text")
			}
			seen[literal.token] = true
		}
	}
	items := append([]TranslationText(nil), masked.texts...)
	for i := range items {
		items[i].Text = strings.ReplaceAll(items[i].Text, "Hello", "Bonjour")
	}
	got, err := applyProtected(masked, items)
	if err != nil || got != strings.ReplaceAll(source, "Hello", "Bonjour") {
		t.Fatal("exact literals or HTML changed", err)
	}
	// Old Apply permits response array reordering; per-ID bindings must retain it.
	items[0], items[1] = items[1], items[0]
	reordered, err := applyProtected(masked, items)
	if err != nil || reordered != got {
		t.Fatal("valid response ID order changed", err)
	}
}

func TestProtectedTranslationRejectsMissingDuplicatedReorderedAndForeignTokens(t *testing.T) {
	masked := protectedFixture(t, `<p>Hello 21+ and 580 g</p><p>Contact 42 people</p>`)
	first, second := masked.parts["t0"][0].token, masked.parts["t0"][1].token
	other := masked.parts["t1"][0].token
	for _, kind := range []string{"missing", "duplicate", "reordered", "cross_id", "unknown", "case", "split", "encoded", "residual", "missing_id", "duplicate_id"} {
		t.Run(kind, func(t *testing.T) {
			items := append([]TranslationText(nil), masked.texts...)
			switch kind {
			case "missing":
				items[0].Text = strings.Replace(items[0].Text, first, "", 1)
			case "duplicate":
				items[0].Text += first
			case "reordered":
				items[0].Text = strings.NewReplacer(first, second, second, first).Replace(items[0].Text)
			case "cross_id":
				items[0].Text = strings.Replace(items[0].Text, first, other, 1)
				items[1].Text = strings.Replace(items[1].Text, other, first, 1)
			case "unknown":
				items[0].Text = strings.Replace(items[0].Text, first, translationLiteralStem+"_"+strings.Repeat("p", 32)+"_z__", 1)
			case "case":
				items[0].Text = strings.Replace(items[0].Text, first, strings.ToLower(first), 1)
			case "split":
				items[0].Text = strings.Replace(items[0].Text, first, first[:20]+" "+first[20:], 1)
			case "encoded":
				items[0].Text = strings.Replace(items[0].Text, first, strings.Replace(first, "_", "&#95;", 1), 1)
			case "residual":
				items[0].Text += " __okwhip_literal_broken"
			case "missing_id":
				items[0].ID = "unknown"
			case "duplicate_id":
				items[1].ID = items[0].ID
			}
			if value, err := applyProtected(masked, items); value != "" || !errors.Is(err, ErrTranslation) {
				t.Fatal("altered binding accepted", err)
			}
		})
	}
}

func TestProtectedTranslationRetainsFinalNumberHTMLAndNativeActionGates(t *testing.T) {
	masked := protectedFixture(t, `<p>Hello 21+</p>`)
	for _, addition := range []string{" 42", " other@example.com", " https://other.example.com/", " {{.Injected}}", " [injected]"} {
		items := append([]TranslationText(nil), masked.texts...)
		items[0].Text += addition
		if value, err := applyProtected(masked, items); value != "" || !errors.Is(err, ErrTranslation) {
			t.Fatal("new protected value or native action admitted", err)
		}
	}
	items := append([]TranslationText(nil), masked.texts...)
	items[0].Text = "<b>" + items[0].Text + "</b>"
	html, err := applyProtected(masked, items)
	if err != nil || strings.Contains(html, "<b>") || !strings.Contains(html, "&lt;b&gt;") {
		t.Fatal("HTML text bypassed original escaping", err)
	}
	boundary := protectedFixture(t, `<p>Hello 21+{{printf "%s" .Name}}</p>`)
	items = append([]TranslationText(nil), boundary.texts...)
	items[0].Text += "{"
	if value, err := applyProtected(boundary, items); value != "" || translationFailureCode(err) != "invalid_translation:NATIVE_ACTION_CHANGED" {
		t.Fatal("native action boundary gate changed", err)
	}
}

func TestProtectedTranslationCollisionReservedSyntaxEntropyAndExpansionBounds(t *testing.T) {
	doc, err := ExtractTranslation("<p>Hello " + strings.Repeat("a", 32) + " 21+</p>")
	if err != nil {
		t.Fatal(err)
	}
	entropy := append(make([]byte, 16), bytes.Repeat([]byte{1}, 16)...)
	masked, err := protectTranslation(doc, bytes.NewReader(entropy))
	if err != nil || masked.nonce == strings.Repeat("a", 32) {
		t.Fatal("nonce collision was not regenerated", err)
	}
	if _, err := applyProtected(masked, masked.texts); err != nil {
		t.Fatal(err)
	}
	if _, err = protectTranslation(doc, bytes.NewReader(make([]byte, 8*16))); translationFailureCode(err) != "invalid_translation:PROTECTED_VALUE" {
		t.Fatal("exhausted nonce collisions did not fail closed", err)
	}
	for _, source := range []string{`<p>Hello __OKWHIP_LITERAL_reserved</p>`, `<p>Hello __okwhip_literal</p>`, `<p>Hello __OKWHIP_LITER&#65;L</p>`} {
		doc, err := ExtractTranslation(source)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = protectTranslation(doc, nil); translationFailureCode(err) != "invalid_translation:PROTECTED_VALUE" {
			t.Fatal("ambiguous reserved source was accepted", err)
		}
	}
	doc, _ = ExtractTranslation(`<p>Hello 21+</p>`)
	if _, err = protectTranslation(doc, bytes.NewReader(nil)); translationFailureCode(err) != "invalid_translation:UNKNOWN" {
		t.Fatal("entropy failure did not fail closed")
	}
	doc, err = ExtractTranslation("<p>Hello " + strings.Repeat("1 x ", 1000) + "</p>")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = protectTranslation(doc, bytes.NewReader(bytes.Repeat([]byte{1}, 16))); translationFailureCode(err) != "invalid_translation:OUTPUT_LIMIT" {
		t.Fatal("mask expansion bypassed original text bound", err)
	}
}

func TestProtectedTranslationStrictJSONIsNeverRepaired(t *testing.T) {
	masked := protectedFixture(t, `<p>Hello 21+</p>`)
	valid := translationOutput(masked.texts)
	for _, raw := range []string{"", " \n\t", "```json\n" + valid + "\n```", valid + `{}`, `{"translations":[`, `{"translations":[],"extra":"private"}`, `{"translations":[{"id":"t0","text":1}]}`} {
		if value, err := masked.restore(raw); value != "" || !errors.Is(err, ErrTranslation) {
			t.Fatal("invalid JSON was repaired or accepted", err)
		}
	}
}

func TestProtectedTranslationActualLocalHTMLRetainsFourImagesAndAllFacts(t *testing.T) {
	path := os.Getenv("EMAIL_LANGUAGE_HTML_FIXTURE")
	if path == "" {
		t.Skip("requires explicit local public email HTML")
	}
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	masked := protectedFixture(t, string(source))
	items := append([]TranslationText(nil), masked.texts...)
	count := 0
	for i := range items {
		count += len(masked.parts[items[i].ID])
		items[i].Text = "中文译文 " + items[i].Text
	}
	translated, err := applyProtected(masked, items)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := masked.document.Apply(translationOutput(masked.document.Texts()))
	if err != nil || strings.ReplaceAll(translated, "中文译文 ", "") != identity || strings.Count(translated, "<img ") != 4 {
		t.Fatal("protected values/images/structure changed", err)
	}
	t.Logf("offline source_bytes=%d spans=%d exact_protected_literals=%d images=4", len(source), len(items), count)
}
