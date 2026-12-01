package email_template

import (
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

const translationLiteralStem = "__OKWHIP_LITERAL"

// Pure-letter nonces/ordinals do not introduce numeric protectedParts. Each
// occurrence, including repeated equal literals, gets its own opaque token.
var translationLiteralToken = regexp.MustCompile(`__OKWHIP_LITERAL_[a-p]{32}_[a-z]+__`)

type translationLiteral struct{ token, value string }
type protectedTranslation struct {
	document *TranslationDocument
	texts    []TranslationText
	parts    map[string][]translationLiteral
	nonce    string
}

func protectTranslation(doc *TranslationDocument, entropy io.Reader) (*protectedTranslation, error) {
	texts := doc.Texts()
	var original strings.Builder
	original.WriteString(doc.source)
	for _, text := range texts {
		original.WriteString("\n")
		original.WriteString(text.Text)
	}
	source := original.String()
	// Reserved syntax in source is rejected before any model call, rather than
	// confusing user text with generated tokens or silently restoring it.
	if strings.Contains(strings.ToUpper(source), translationLiteralStem) {
		return nil, translationInvalid("PROTECTED_VALUE")
	}
	var nonce string
	for attempt := 0; attempt < 8; attempt++ {
		var random [16]byte
		if entropy == nil {
			return nil, translationInvalid("UNKNOWN")
		}
		if _, err := io.ReadFull(entropy, random[:]); err != nil {
			return nil, translationInvalid("UNKNOWN")
		}
		var letters [32]byte
		for i, value := range random {
			letters[2*i], letters[2*i+1] = 'a'+value>>4, 'a'+value&15
		}
		nonce = string(letters[:])
		if !strings.Contains(source, nonce) {
			break
		}
		nonce = ""
	}
	if nonce == "" {
		return nil, translationInvalid("PROTECTED_VALUE")
	}
	masked := &protectedTranslation{document: doc, parts: make(map[string][]translationLiteral), nonce: nonce}
	ordinal, total := 0, 0
	for _, item := range texts {
		var value strings.Builder
		offset := 0
		for _, position := range protectedText.FindAllStringIndex(item.Text, -1) {
			token := translationLiteralStem + "_" + nonce + "_" + translationOrdinal(ordinal) + "__"
			ordinal++
			masked.parts[item.ID] = append(masked.parts[item.ID], translationLiteral{token: token, value: item.Text[position[0]:position[1]]})
			value.WriteString(item.Text[offset:position[0]])
			value.WriteString(token)
			offset = position[1]
		}
		value.WriteString(item.Text[offset:])
		item.Text = value.String()
		total += len(item.Text)
		if total > 16000 || len(item.Text) > 24000 {
			return nil, translationInvalid("OUTPUT_LIMIT")
		}
		masked.texts = append(masked.texts, item)
	}
	return masked, nil
}

func translationOrdinal(value int) string {
	var result []byte
	for {
		result = append([]byte{byte('a' + value%26)}, result...)
		value /= 26
		if value == 0 {
			return string(result)
		}
	}
}

// Restore only our own exact per-ID ordered tokens in already valid complete
// JSON. No JSON repair, token guessing, raw literal fallback or provider retry.
// The original document.Apply remains the final unchanged admission predicate.
func (masked *protectedTranslation) restore(raw string) (string, error) {
	if len(raw) > 128<<10 || !utf8.ValidString(raw) {
		return "", translationInvalid("OUTPUT_LIMIT")
	}
	var output struct {
		Translations []TranslationText `json:"translations"`
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&output); err != nil {
		return "", translationJSONInvalid(raw, err)
	}
	if len(output.Translations) != len(masked.texts) {
		return "", translationInvalid("TEXT_COUNT")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return "", translationInvalid("JSON_TRAILING")
	}
	expected := make(map[string]bool, len(masked.texts))
	for _, item := range masked.texts {
		expected[item.ID] = true
	}
	seen := make(map[string]bool, len(masked.texts))
	for i, item := range output.Translations {
		if seen[item.ID] {
			return "", translationInvalid("TEXT_ID_DUPLICATE")
		}
		seen[item.ID] = true
		if !expected[item.ID] {
			return "", translationInvalid("TEXT_ID_MISSING")
		}
		if !utf8.ValidString(item.Text) || strings.TrimSpace(item.Text) == "" || len(item.Text) > 24000 || strings.ContainsRune(item.Text, 0) {
			return "", translationInvalid("TEXT_INVALID")
		}
		parts := masked.parts[item.ID]
		positions := translationLiteralToken.FindAllStringIndex(item.Text, -1)
		if len(positions) != len(parts) {
			return "", translationInvalid("PROTECTED_COUNT")
		}
		prose := translationLiteralToken.ReplaceAllString(item.Text, "")
		if strings.Contains(strings.ToUpper(prose), translationLiteralStem) || strings.Contains(prose, masked.nonce) {
			return "", translationInvalid("PROTECTED_VALUE")
		}
		var restored strings.Builder
		offset := 0
		for index, position := range positions {
			if item.Text[position[0]:position[1]] != parts[index].token {
				return "", translationInvalid("PROTECTED_VALUE")
			}
			restored.WriteString(item.Text[offset:position[0]])
			restored.WriteString(parts[index].value)
			offset = position[1]
		}
		restored.WriteString(item.Text[offset:])
		output.Translations[i].Text = restored.String()
	}
	value, err := json.Marshal(output)
	if err != nil {
		return "", translationInvalid("JSON_INVALID")
	}
	return string(value), nil
}
