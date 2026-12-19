package mailprovider

import (
	"errors"
	"net/mail"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxSenderIdentities = 5

var (
	ErrSenderIdentity  = errors.New("请选择当前已配置的 HTTPS 发件身份")
	errSenderAddress   = errors.New("发件地址须使用已允许的域名和专用发件邮箱")
	errSenderName      = errors.New("发件显示名须为 1 至 80 个字符，且不能含控制字符或尖括号")
	errReplyAddress    = errors.New("回复地址须与发件地址属于同一发件域名，并确认已实际收过回复")
	errSenderDuplicate = errors.New("发件地址不能重复")
	errSenderLimit     = errors.New("HTTPS 发件身份最多 5 个")
)

type SenderIdentity struct {
	Email          string `json:"email"`
	DisplayName    string `json:"display_name"`
	ReplyTo        string `json:"reply_to"`
	ReplyConfirmed bool   `json:"reply_confirmed"`
}

func (s SenderIdentity) From() string {
	return (&mail.Address{Name: s.DisplayName, Address: s.Email}).String()
}

// ResolveSender verifies a proposed campaign identity against the current
// HTTPS configuration. Callers supply only the email, never the display name
// or Reply-To from a request.
func ResolveSender(email string) (SenderIdentity, error) {
	settingsMu.Lock()
	value, err := readSaved()
	settingsMu.Unlock()
	if err != nil {
		return SenderIdentity{}, ErrDisabled
	}
	if _, err := configFromSaved(value); err != nil {
		return SenderIdentity{}, err
	}
	email, ok := identityAddress(email)
	if !ok {
		return SenderIdentity{}, ErrSenderIdentity
	}
	identity, err := normalizeSenderIdentities(value.SenderIdentities, value.Domains)
	if err != nil {
		return SenderIdentity{}, ErrSenderIdentity
	}
	for _, sender := range identity {
		if strings.EqualFold(sender.Email, email) {
			return sender, nil
		}
	}
	return SenderIdentity{}, ErrSenderIdentity
}

func confirmedSenderEmail(identities []SenderIdentity, email string, domains []string) string {
	if email == "" {
		return ""
	}
	confirmed, err := normalizeSenderIdentities(identities, domains)
	if err != nil {
		return ""
	}
	for _, sender := range confirmed {
		if strings.EqualFold(sender.Email, email) {
			return sender.Email
		}
	}
	return ""
}

func normalizeSenderIdentities(input []SenderIdentity, domains []string) ([]SenderIdentity, error) {
	if len(input) > MaxSenderIdentities {
		return nil, errSenderLimit
	}
	out := make([]SenderIdentity, 0, len(input))
	seen := make(map[string]bool, len(input))
	for _, identity := range input {
		email, ok := identityAddress(identity.Email)
		domain := domainOf(email)
		if !ok || !slices.Contains(domains, domain) || isReservedSender(email) {
			return nil, errSenderAddress
		}
		key := strings.ToLower(email)
		if seen[key] {
			return nil, errSenderDuplicate
		}
		name := strings.TrimSpace(identity.DisplayName)
		if name == "" || !utf8.ValidString(identity.DisplayName) || utf8.RuneCountInString(name) > 80 ||
			strings.ContainsAny(name, "<>") || strings.ContainsFunc(identity.DisplayName, unicode.IsControl) {
			return nil, errSenderName
		}
		reply, ok := identityAddress(identity.ReplyTo)
		if !ok || !identity.ReplyConfirmed || domainOf(reply) != domain {
			return nil, errReplyAddress
		}
		out = append(out, SenderIdentity{Email: email, DisplayName: name, ReplyTo: reply, ReplyConfirmed: true})
		seen[key] = true
	}
	return out, nil
}

func identityAddress(raw string) (string, bool) {
	if strings.ContainsFunc(raw, unicode.IsControl) {
		return "", false
	}
	value := strings.TrimSpace(raw)
	address, err := mail.ParseAddress(value)
	if err != nil || address.Name != "" || address.Address != value || len(value) > 254 {
		return "", false
	}
	at := strings.LastIndexByte(value, '@')
	if at <= 0 || at > 64 || !domainPattern.MatchString(domainOf(value)) {
		return "", false
	}
	for _, letter := range value[:at] {
		if letter >= utf8.RuneSelf {
			return "", false
		}
	}
	return value[:at+1] + domainOf(value), true
}

func isReservedSender(email string) bool {
	local, _, _ := strings.Cut(strings.ToLower(email), "@")
	local, _, _ = strings.Cut(local, "+")
	switch local {
	case "contact", "noreply", "no-reply", "postmaster", "abuse":
		return true
	}
	return false
}
