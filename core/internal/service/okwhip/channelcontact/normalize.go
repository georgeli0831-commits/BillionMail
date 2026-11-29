package channelcontact

import (
	"billionmail-core/internal/service/okwhip/channelcontact/syntax"
	"net"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

var domainLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func NormalizePhone(raw string) (string, error)         { return syntax.NormalizePhone(raw) }
func ParseWhatsAppURL(raw string) (WhatsAppLink, error) { return syntax.ParseWhatsAppURL(raw) }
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

// sourceURL validates only a reference's bounded syntax; no resolution/fetch is
// performed, and the reference does not become independently verified evidence.
func sourceURL(raw string) bool {
	if !cleanText(raw, 2048) || raw == "" || strings.TrimSpace(raw) != raw || strings.Contains(raw, "\\") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.Fragment != "" || u.Port() != "" && u.Port() != "443" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if net.ParseIP(host) != nil || len(host) > 253 || !strings.Contains(host, ".") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".internal") {
		return false
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if !domainLabel.MatchString(label) {
			return false
		}
	}
	last := labels[len(labels)-1]
	return strings.IndexFunc(last, func(char rune) bool { return char >= 'a' && char <= 'z' }) >= 0
}
