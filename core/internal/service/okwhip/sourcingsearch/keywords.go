package sourcingsearch

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

func tokens(value string) []string {
	return strings.FieldsFunc(strings.ToLower(value), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func word(r rune) bool {
	return unicode.IsLetter(r) && !unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) || unicode.IsDigit(r) || r == '_'
}

func exactPhrase(value, term string) bool {
	value, term = strings.ToLower(value), strings.ToLower(term)
	if term == "" {
		return false
	}
	first, _ := utf8.DecodeRuneInString(term)
	last, _ := utf8.DecodeLastRuneInString(term)
	for start := 0; start < len(value); {
		index := strings.Index(value[start:], term)
		if index < 0 {
			return false
		}
		index += start
		end := index + len(term)
		left, right := true, true
		if index > 0 && word(first) {
			previous, _ := utf8.DecodeLastRuneInString(value[:index])
			left = !word(previous)
		}
		if end < len(value) && word(last) {
			next, _ := utf8.DecodeRuneInString(value[end:])
			right = !word(next)
		}
		if left && right {
			return true
		}
		start = index + 1
	}
	return false
}

func stem(value string) string {
	if len(value) < 5 {
		return value
	}
	if !strings.HasSuffix(value, "s") && !strings.HasSuffix(value, "ing") && !strings.HasSuffix(value, "ed") {
		return value
	}
	for _, r := range value {
		if r < 'a' || r > 'z' {
			return value
		}
	}
	if strings.HasSuffix(value, "ies") && len(value) > 5 {
		return value[:len(value)-3] + "y"
	}
	if strings.HasSuffix(value, "sses") || strings.HasSuffix(value, "ches") || strings.HasSuffix(value, "shes") || strings.HasSuffix(value, "xes") {
		return value[:len(value)-2]
	}
	if strings.HasSuffix(value, "ing") && len(value) > 6 {
		return value[:len(value)-3]
	}
	if strings.HasSuffix(value, "ed") && len(value) > 5 {
		return value[:len(value)-2]
	}
	if strings.HasSuffix(value, "s") && !strings.HasSuffix(value, "ss") {
		return value[:len(value)-1]
	}
	return value
}

func letterWord(value string) bool {
	for _, r := range value {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return true
}

// closeWord is bounded Levenshtein distance <=1, with no transposition rule.
// Numeric strings and words shorter than five characters remain exact.
func closeWord(left, right string) bool {
	if left == right || stem(left) == stem(right) {
		return true
	}
	leftLength, rightLength := utf8.RuneCountInString(left), utf8.RuneCountInString(right)
	if leftLength < 5 || rightLength < 5 || leftLength-rightLength > 1 || rightLength-leftLength > 1 || !letterWord(left) || !letterWord(right) {
		return false
	}
	i, j, edits := 0, 0, 0
	for i < len(left) && j < len(right) {
		leftRune, leftSize := utf8.DecodeRuneInString(left[i:])
		rightRune, rightSize := utf8.DecodeRuneInString(right[j:])
		if leftRune == rightRune {
			i += leftSize
			j += rightSize
			continue
		}
		edits++
		if edits > 1 {
			return false
		}
		if leftLength >= rightLength {
			i += leftSize
		}
		if rightLength >= leftLength {
			j += rightSize
		}
	}
	if i < len(left) || j < len(right) {
		edits++
	}
	return edits <= 1
}

func fuzzyPhrase(words []string, term string) bool {
	requested := tokens(term)
	if len(requested) == 0 || len(requested) > len(words) {
		return false
	}
	for index := 0; index <= len(words)-len(requested); index++ {
		matched := true
		for offset, token := range requested {
			if !closeWord(words[index+offset], token) {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}
