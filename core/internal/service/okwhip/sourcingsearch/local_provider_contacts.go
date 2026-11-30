package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/channelcontact/syntax"
	"net/mail"
	"regexp"
	"strings"
)

var foundEmail = regexp.MustCompile(`[A-Za-z0-9.!#$%&'*+/=?^_` + "`" + `{|}~-]+@[A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?\.[A-Za-z]{2,63}`)
var foundWhatsApp = regexp.MustCompile(`(?i)https://wa\.me/[0-9]{6,15}(?:[^\s<>"']*)`)

func foundEmailValue(value string) bool {
	if len(value) > 254 || !strings.Contains(value, "@") || strings.ContainsAny(value, "\r\n") {
		return false
	}
	parsed, err := mail.ParseAddress(value)
	return err == nil && parsed.Address == value && strings.Contains(strings.SplitN(value, "@", 2)[1], ".")
}

func whatsappCanonical(value string) string {
	link, err := syntax.ParseWhatsAppURL(value)
	if err != nil {
		return ""
	}
	return link.Canonical
}

func searchContacts(source, text string) []LocalSearchContact {
	result := []LocalSearchContact{}
	seen := map[string]bool{}
	appendContact := func(channel, value string) {
		if len(result) >= 10 || seen[value] {
			return
		}
		seen[value] = true
		result = append(result, LocalSearchContact{Channel: channel, Value: value, Status: "unverified_search_result", Sources: []string{source}})
	}
	for _, value := range foundEmail.FindAllString(text, 10) {
		if foundEmailValue(value) {
			appendContact("email", value)
		}
	}
	if canonical := whatsappCanonical(source); canonical != "" {
		appendContact("whatsapp", canonical)
	}
	for _, value := range foundWhatsApp.FindAllString(text, 10) {
		if canonical := whatsappCanonical(value); canonical != "" {
			appendContact("whatsapp", canonical)
		}
	}
	return result
}

func contactIntent(query, channel string) (string, error) {
	switch channel {
	case "", "any":
		return query, nil
	case "email":
		query += " email contact"
	case "whatsapp":
		query += " WhatsApp wa.me"
	default:
		return "", errLocalConfig
	}
	if len([]rune(query)) > 600 || len(strings.Fields(query)) > 75 {
		return "", errLocalConfig
	}
	return query, nil
}
