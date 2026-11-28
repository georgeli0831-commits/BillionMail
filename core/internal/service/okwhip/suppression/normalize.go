package suppression

import (
	"net/mail"
	"strings"

	"golang.org/x/net/idna"
)

// Normalize changes lookup keys only. Callers retain original recipient values.
func Normalize(kind, value string) (string, error) {
	value = strings.TrimSpace(value)
	if kind == "domain" {
		return normalizeDomain(value)
	}
	if kind != "email" {
		return "", &ValidationError{"kind must be email or domain"}
	}
	address, err := mail.ParseAddress(value)
	if err != nil || address.Address != value || len(value) > 320 {
		return "", &ValidationError{"invalid email address"}
	}
	separator := strings.LastIndexByte(value, '@')
	if separator < 1 {
		return "", &ValidationError{"invalid email address"}
	}
	local := value[:separator]
	for _, character := range local {
		if character > 127 || character < 33 {
			return "", &ValidationError{"email lookup requires an ASCII local part"}
		}
	}
	domain, err := normalizeDomain(value[separator+1:])
	if err != nil {
		return "", err
	}
	return strings.ToLower(local) + "@" + domain, nil
}

func normalizeDomain(value string) (string, error) {
	domain, err := idna.Lookup.ToASCII(strings.ToLower(value))
	if err != nil || len(domain) == 0 || len(domain) > 253 {
		return "", &ValidationError{"invalid domain"}
	}
	for _, label := range strings.Split(domain, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", &ValidationError{"invalid domain"}
		}
		for _, character := range label {
			if !(character >= 'a' && character <= 'z' || character >= '0' && character <= '9' || character == '-') {
				return "", &ValidationError{"invalid domain"}
			}
		}
	}
	return domain, nil
}
