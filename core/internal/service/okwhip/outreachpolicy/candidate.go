// Package outreachpolicy checks candidate evidence and plans possible contact
// times. Passing these tests never supplies marketing consent or authorizes a
// delivery. The caller must recheck permission and global suppression in the
// transaction that reserves a dispatch.
package outreachpolicy

import (
	"errors"
	"net"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
	"golang.org/x/text/unicode/norm"
)

const PublicBusinessContact = "public_business_contact"

type Candidate struct {
	Basis      string `json:"basis"`
	Email      string `json:"email"`
	Country    string `json:"country"`
	State      string `json:"state"`
	Category   string `json:"category"`
	SourceURL  string `json:"source_url"`
	Verified   bool   `json:"verified"`   // Reviewer saw the exact address and checked the US business.
	Suppressed bool   `json:"suppressed"` // Must come from a current server-side check.
}

var (
	ErrEvidence   = errors.New("请核对公开来源网页及其中列出的确切商务邮箱")
	ErrBusiness   = errors.New("仅限核实过的美国企业邮箱")
	ErrCategory   = errors.New("企业分类缺失或不符合食品业务要求")
	ErrSuppressed = errors.New("该地址或域名已禁止联系")
	ErrDomain     = errors.New("该企业最近 30 天已有其他联系人或联系历史无法核实")
)

func registeredDomain(host string) (string, bool) {
	name, err := idna.Lookup.ToASCII(strings.ToLower(host))
	if err != nil || name == "" || len(name) > 253 || net.ParseIP(name) != nil {
		return "", false
	}
	for _, label := range strings.Split(name, ".") {
		if len(label) == 0 || len(label) > 63 {
			return "", false
		}
	}
	_, icann := publicsuffix.PublicSuffix(name)
	key, err := publicsuffix.EffectiveTLDPlusOne(name)
	return key, icann && err == nil
}

// Never fetch untrusted input. A public directory can be on a different
// registered domain, so the human evidence check is intentionally separate.
func publicPage(raw string) bool {
	if len(raw) == 0 || len(raw) > 2048 || strings.IndexFunc(raw, unicode.IsSpace) >= 0 ||
		strings.Contains(raw, "\\") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Host == "" || strings.HasSuffix(u.Host, ":") ||
		(u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	if port := u.Port(); port != "" && !(u.Scheme == "https" && port == "443" || u.Scheme == "http" && port == "80") {
		return false
	}
	_, ok := registeredDomain(u.Hostname())
	return ok
}

// Block local variants (e.g. yahoo.co.uk) and subdomains as well.
func personal(domain string) bool {
	provider, _, _ := strings.Cut(domain, ".")
	switch provider {
	case "gmail", "googlemail", "yahoo", "ymail", "rocketmail", "outlook", "hotmail", "msn", "live",
		"aol", "aim", "icloud", "me", "mac", "qq", "foxmail", "163", "126", "yeah", "sina", "sohu",
		"proton", "protonmail", "pm", "gmx", "mail", "yandex", "fastmail", "tutanota", "tuta", "hey",
		"comcast", "att", "verizon", "sbcglobal", "bellsouth", "earthlink", "cox", "optonline":
		return true
	}
	return false
}

func businessDomain(email string) (string, error) {
	local, host, ok := strings.Cut(email, "@")
	address, err := mail.ParseAddress(email)
	if !ok || len(local) > 64 || len(email) > 254 || err != nil || address.Address != email ||
		strings.IndexFunc(local, func(r rune) bool { return r <= 32 || r >= 127 }) >= 0 {
		return "", ErrBusiness
	}
	key, valid := registeredDomain(host)
	if !valid || personal(key) {
		return "", ErrBusiness
	}
	return key, nil
}

var excluded = regexp.MustCompile(`\b(?:tobacco|cigars?|cigarettes?|vapes?|vaping|vapor|vapour|(?:smoke|vape) ?(?:shops?|stores?)|head ?shops?|e ?cigs?|e ?cigarettes?|recreation(?:al)?|entertainment|inhalation|night ?clubs?|party supplies)\b|烟店|煙店|烟草|煙草|电子烟|電子煙|娱乐|娛樂|吸入`)

func categoryAllowed(category string) bool {
	words := strings.FieldsFunc(strings.ToLower(norm.NFKC.String(category)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	value := strings.Join(words, " ")
	switch value {
	case "", "n a", "unknown", "unclassified", "smoke", "未分类", "未知":
		return false
	}
	return !excluded.MatchString(value)
}

// Validate returns the key for a single-company reservation. Public evidence
// is kept out of the opt-in registry and cannot grant a Resend consent.
func Validate(c Candidate) (string, error) {
	if c.Suppressed {
		return "", ErrSuppressed
	}
	if c.Basis != PublicBusinessContact || !c.Verified || !publicPage(c.SourceURL) {
		return "", ErrEvidence
	}
	switch strings.ToUpper(strings.TrimSpace(c.Country)) {
	case "US", "USA", "U.S.", "U.S.A.", "UNITED STATES", "UNITED STATES OF AMERICA", "美国", "美國":
	default:
		return "", ErrBusiness
	}
	if !categoryAllowed(c.Category) {
		return "", ErrCategory
	}
	return businessDomain(c.Email)
}

// CheckDomain expects the last reserved or contacted address for this
// registered domain across all mailboxes, read while holding the domain lock.
// Further contact with that same person must still pass Sequence.Due.
func CheckDomain(email, lastEmail string, lastAt, now time.Time) error {
	domain, err := businessDomain(email)
	if err != nil {
		return err
	}
	if now.IsZero() {
		return ErrDomain
	}
	if lastEmail == "" && lastAt.IsZero() {
		return nil
	}
	previous, err := businessDomain(lastEmail)
	if err != nil || previous != domain || lastAt.IsZero() || lastAt.After(now) {
		return ErrDomain
	}
	if !strings.EqualFold(lastEmail, email) && now.Sub(lastAt) < 30*24*time.Hour {
		return ErrDomain
	}
	return nil
}
