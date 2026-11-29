// Package syntax provides bounded contact syntax without sourcing/database dependencies.
package syntax

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

var ErrInvalidPhone = errors.New("explicit international phone required")
var ErrInvalidWhatsAppURL = errors.New("explicit official WhatsApp link required")

type WhatsAppLink struct {
	Canonical string `json:"canonical"`
	PhoneE164 string `json:"phone_e164"`
}

var international = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)
var linkPath = regexp.MustCompile(`^/[1-9][0-9]{6,14}$`)

func cleanText(raw string, max int) bool {
	if !utf8.ValidString(raw) || utf8.RuneCountInString(raw) > max {
		return false
	}
	for _, char := range raw {
		if char < 32 || char == 127 {
			return false
		}
	}
	return true
}

func NormalizePhone(raw string) (string, error) {
	if !cleanText(raw, 80) {
		return "", ErrInvalidPhone
	}
	raw = strings.Trim(raw, " ")
	if len(raw) < 2 || raw[0] != '+' {
		return "", ErrInvalidPhone
	}
	var digits strings.Builder
	depth, groupDigits := 0, 0
	for _, char := range raw[1:] {
		switch {
		case char >= '0' && char <= '9':
			digits.WriteRune(char)
			if depth == 1 {
				groupDigits++
			}
		case char == '(':
			if depth != 0 {
				return "", ErrInvalidPhone
			}
			depth, groupDigits = 1, 0
		case char == ')':
			if depth != 1 || groupDigits == 0 {
				return "", ErrInvalidPhone
			}
			depth = 0
		case char == ' ' || char == '-':
		default:
			return "", ErrInvalidPhone
		}
	}
	canonical := "+" + digits.String()
	// Do not guess whether a parenthesized trunk zero should be discarded.
	if depth != 0 || strings.Contains(strings.ReplaceAll(raw, " ", ""), "(0)") || strings.HasSuffix(raw, "-") || !international.MatchString(canonical) {
		return "", ErrInvalidPhone
	}
	return canonical, nil
}

func ParseWhatsAppURL(raw string) (WhatsAppLink, error) {
	if !cleanText(raw, 2048) || strings.Contains(raw, "\\") {
		return WhatsAppLink{}, ErrInvalidWhatsAppURL
	}
	u, err := url.Parse(strings.Trim(raw, " "))
	if err != nil || !strings.EqualFold(u.Scheme, "https") || !strings.EqualFold(u.Host, "wa.me") || u.User != nil || u.Opaque != "" || u.Fragment != "" || u.RawPath != "" || !linkPath.MatchString(u.Path) {
		return WhatsAppLink{}, ErrInvalidWhatsAppURL
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(query) > 1 {
		return WhatsAppLink{}, ErrInvalidWhatsAppURL
	}
	for key, values := range query {
		if key != "text" || len(values) != 1 || !utf8.ValidString(values[0]) {
			return WhatsAppLink{}, ErrInvalidWhatsAppURL
		}
	}
	return WhatsAppLink{Canonical: "https://wa.me" + u.Path, PhoneE164: "+" + u.Path[1:]}, nil
}
