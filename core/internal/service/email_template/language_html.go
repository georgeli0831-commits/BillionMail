package email_template

import (
	"encoding/json"
	"errors"
	"html"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	xhtml "golang.org/x/net/html"
)

var ErrTranslation = errors.New("翻译结果未通过校验；没有创建语言副本")
var protectedText = regexp.MustCompile(`(?s)\{\{.*?\}\}|\{%.*?%\}|\$\{[^}]*\}|\[[^\]\r\n]{1,100}\]|https?://[^\s<>]+|[A-Za-z0-9.!#$%&'*+/=?^_` + "`" + `{|}~-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}|\+?\d(?:[\d.,:/%+\- ]*[\d%+])?`)
var otherTemplateText = regexp.MustCompile(`(?s)\{%.*?%\}|\$\{[^}]*\}|\[[^\]\r\n]{1,100}\]`)

type TranslationText struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type translationSpan struct {
	start, end int
	text       TranslationText
}

type TranslationDocument struct {
	source    string
	spans     []translationSpan
	protected []templateRange
}

type templateRange struct{ start, end int }

// Go template actions can contain quotes, backticks, comments, HTML-looking
// strings and even literal "}}". They must be located before HTML tokenization
// and kept as source bytes, rather than HTML-escaped or entrusted to the model.
func nativeTemplateRanges(source string) ([]templateRange, error) {
	ranges := []templateRange{}
	for cursor := 0; cursor < len(source); {
		relative := strings.Index(source[cursor:], "{{")
		if relative < 0 {
			break
		}
		start := cursor + relative
		i := start + 2
		var quote byte
		closed := false
		for i < len(source) {
			if quote != 0 {
				if source[i] == '\\' && quote != '`' {
					i += 2
					continue
				}
				if source[i] == quote {
					quote = 0
				}
				i++
				continue
			}
			if strings.HasPrefix(source[i:], "/*") {
				end := strings.Index(source[i+2:], "*/")
				if end < 0 {
					return nil, ErrTranslation
				}
				i += 2 + end + 2
				continue
			}
			if source[i] == '"' || source[i] == '\'' || source[i] == '`' {
				quote = source[i]
				i++
				continue
			}
			if strings.HasPrefix(source[i:], "}}") {
				cursor = i + 2
				ranges = append(ranges, templateRange{start, cursor})
				closed = true
				break
			}
			i++
		}
		if !closed {
			return nil, ErrTranslation
		}
	}
	return ranges, nil
}

func protectedTemplateRanges(source string) ([]templateRange, error) {
	ranges, err := nativeTemplateRanges(source)
	if err != nil {
		return nil, err
	}
	for _, pair := range otherTemplateText.FindAllStringIndex(source, -1) {
		ranges = append(ranges, templateRange{pair[0], pair[1]})
	}
	sort.Slice(ranges, func(i, j int) bool {
		if ranges[i].start == ranges[j].start {
			return ranges[i].end < ranges[j].end
		}
		return ranges[i].start < ranges[j].start
	})
	merged := []templateRange{}
	for _, part := range ranges {
		if len(merged) > 0 && part.start <= merged[len(merged)-1].end {
			if part.end > merged[len(merged)-1].end {
				merged[len(merged)-1].end = part.end
			}
			continue
		}
		merged = append(merged, part)
	}
	return merged, nil
}

// A range may contain literal text on either side of several protected tokens.
// Only the literal pieces become translation spans; source tokens never do.
func (doc *TranslationDocument) appendRange(start, end int, trim bool) {
	appendLiteral := func(left, right int) {
		raw := doc.source[left:right]
		if trim {
			left += len(raw) - len(strings.TrimLeft(raw, " \t\r\n\f"))
			right -= len(raw) - len(strings.TrimRight(raw, " \t\r\n\f"))
		}
		if right <= left {
			return
		}
		text := html.UnescapeString(doc.source[left:right])
		if strings.TrimSpace(text) == "" || strings.TrimSpace(protectedText.ReplaceAllString(text, "")) == "" {
			return
		}
		doc.spans = append(doc.spans, translationSpan{start: left, end: right, text: TranslationText{Text: text}})
	}
	cursor := start
	index := sort.Search(len(doc.protected), func(i int) bool { return doc.protected[i].end > start })
	for ; index < len(doc.protected) && doc.protected[index].start < end; index++ {
		part := doc.protected[index]
		if part.start > cursor {
			appendLiteral(cursor, part.start)
		}
		if part.end > cursor {
			cursor = part.end
		}
		if cursor >= end {
			return
		}
	}
	if cursor < end {
		appendLiteral(cursor, end)
	}
}

func protectedParts(text string) []string {
	return protectedText.FindAllString(text, -1)
}

// Tokenizer offsets let us replace text without reserializing Outlook comments,
// markup, image URLs, styles or template expressions in attributes.
func ExtractTranslation(source string) (*TranslationDocument, error) {
	if !utf8.ValidString(source) || strings.TrimSpace(source) == "" || len(source) > 256<<10 || strings.ContainsRune(source, 0) {
		return nil, ErrTranslation
	}
	protected, err := protectedTemplateRanges(source)
	if err != nil {
		return nil, err
	}
	doc := &TranslationDocument{source: source, protected: protected}
	masked := []byte(source)
	for _, part := range protected {
		for i := part.start; i < part.end; i++ {
			masked[i] = '~'
		}
	}
	z := xhtml.NewTokenizer(strings.NewReader(string(masked)))
	offset, blocked := 0, []string{}
	textBytes := 0
	for {
		kind := z.Next()
		if kind == xhtml.ErrorToken {
			if z.Err() != io.EOF {
				return nil, ErrTranslation
			}
			break
		}
		raw := string(z.Raw())
		start := offset
		offset += len(raw)
		if kind == xhtml.StartTagToken || kind == xhtml.SelfClosingTagToken {
			token := z.Token()
			skip := token.Data == "style" || token.Data == "script" || token.Data == "code" || token.Data == "pre"
			for _, attr := range token.Attr {
				skip = skip || attr.Key == "translate" && attr.Val == "no" || attr.Key == "class" && strings.Contains(" "+attr.Val+" ", " notranslate ")
			}
			void := strings.Contains(" area base br col embed hr img input link meta param source track wbr ", " "+token.Data+" ")
			if kind == xhtml.StartTagToken && !void && (skip || len(blocked) > 0) {
				blocked = append(blocked, token.Data)
			}
			if len(blocked) == 0 && !skip {
				for _, span := range attributeSpans(raw, start) {
					doc.appendRange(span.start, span.end, false)
				}
			}
		} else if kind == xhtml.EndTagToken && len(blocked) > 0 {
			tag := z.Token().Data
			for i := len(blocked) - 1; i >= 0; i-- {
				if blocked[i] == tag {
					blocked = blocked[:i]
					break
				}
			}
		} else if kind == xhtml.TextToken && len(blocked) == 0 {
			doc.appendRange(start, start+len(raw), true)
		}
	}
	sort.Slice(doc.spans, func(i, j int) bool { return doc.spans[i].start < doc.spans[j].start })
	for i := range doc.spans {
		doc.spans[i].text.ID = "t" + strconv.Itoa(i)
		textBytes += len(doc.spans[i].text.Text)
	}
	if len(doc.spans) == 0 || len(doc.spans) > 400 || textBytes > 16000 {
		return nil, ErrTranslation
	}
	return doc, nil
}

// Scan complete attributes, including quoted non-translatable values, so an
// alt/title-looking substring inside data/src/style cannot be mistaken for one.
func attributeSpans(raw string, base int) []translationSpan {
	result := []translationSpan{}
	i := 1
	for i < len(raw) && !strings.ContainsRune(" \t\r\n\f/>", rune(raw[i])) {
		i++
	}
	for i < len(raw) {
		for i < len(raw) && strings.ContainsRune(" \t\r\n\f/", rune(raw[i])) {
			i++
		}
		if i >= len(raw) || raw[i] == '>' {
			break
		}
		start := i
		for i < len(raw) && !strings.ContainsRune(" \t\r\n\f=>", rune(raw[i])) {
			i++
		}
		name := strings.ToLower(raw[start:i])
		for i < len(raw) && strings.ContainsRune(" \t\r\n\f", rune(raw[i])) {
			i++
		}
		if i >= len(raw) || raw[i] != '=' {
			continue
		}
		i++
		for i < len(raw) && strings.ContainsRune(" \t\r\n\f", rune(raw[i])) {
			i++
		}
		if i >= len(raw) {
			break
		}
		quote := raw[i]
		quoted := quote == '\'' || quote == '"'
		if quoted {
			i++
		}
		valueStart := i
		for i < len(raw) && (quoted && raw[i] != quote || !quoted && !strings.ContainsRune(" \t\r\n\f>", rune(raw[i]))) {
			i++
		}
		valueEnd := i
		if quoted && i < len(raw) {
			i++
		}
		if (name == "alt" || name == "title") && quoted && valueEnd > valueStart {
			text := html.UnescapeString(raw[valueStart:valueEnd])
			if strings.TrimSpace(text) != "" {
				result = append(result, translationSpan{start: base + valueStart, end: base + valueEnd, text: TranslationText{Text: text}})
			}
		}
	}
	return result
}

func (doc *TranslationDocument) Texts() []TranslationText {
	items := make([]TranslationText, len(doc.spans))
	for i, span := range doc.spans {
		items[i] = span.text
	}
	return items
}

func (doc *TranslationDocument) Apply(raw string) (string, error) {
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
