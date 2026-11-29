package whatsapp

import (
	"billionmail-core/internal/service/okwhip/suppression"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var phonePattern = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)
var refPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:@+-]{0,199}$`)
var languagePattern = regexp.MustCompile(`^[A-Za-z]{2,3}(?:-[A-Za-z]{2,4})?$`)

func bounded(v string, min, max int) bool {
	return utf8.ValidString(v) && utf8.RuneCountInString(v) >= min && utf8.RuneCountInString(v) <= max && !strings.ContainsRune(v, 0)
}

func validProfile(input ProfileInput) bool {
	return input.CompanyID > 0 && bounded(input.DisplayName, 1, 200) && strings.TrimSpace(input.DisplayName) != "" && bounded(input.Notes, 0, 1000)
}

func validateIdentity(input IdentityInput) (IdentityInput, error) {
	input.AccountRef = strings.ToLower(strings.TrimSpace(input.AccountRef))
	input.UserID = strings.TrimSpace(input.UserID)
	input.Phone = strings.TrimSpace(input.Phone)
	input.DisplayName = strings.TrimSpace(input.DisplayName)
	if !validProfile(ProfileInput{input.CompanyID, input.DisplayName, input.Notes}) || !bounded(input.AccountRef, 1, 100) || !refPattern.MatchString(input.AccountRef) || !refPattern.MatchString(input.UserID) || input.Phone != "" && !phonePattern.MatchString(input.Phone) {
		return input, ErrInvalid
	}
	return input, nil
}

func validTime(value int64, future bool) bool {
	if value == 0 {
		return true
	}
	max := time.Now().Add(5 * time.Minute).Unix()
	if future {
		max = time.Now().AddDate(10, 0, 0).Unix()
	}
	return value > 0 && value <= max
}

// These links are references only: this package never fetches them or sends
// them to a provider. Reject credentials, non-public literals and local names.
func imageReference(value string) bool {
	if !bounded(value, 1, 2048) || strings.ContainsAny(value, "\\\r\n\t") {
		return false
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.Fragment != "" || u.Hostname() == "" || u.Port() != "" && u.Port() != "443" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if net.ParseIP(host) != nil || host == "localhost" || !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return false
	}
	_, err = suppression.Normalize("domain", host)
	return err == nil
}

func validDraft(input DraftInput) bool {
	if !oneOf(input.Purpose, "", "service") || input.ID < 0 || input.Version < 0 || input.ID == 0 && input.Version != 0 || input.ID > 0 && input.Version < 1 || !bounded(input.Text, 0, 4000) || !bounded(input.Caption, 0, 1000) || input.Language != "" && !languagePattern.MatchString(input.Language) {
		return false
	}
	if input.Kind == "text" {
		return strings.TrimSpace(input.Text) != "" && input.Caption == "" && input.ImageURL == ""
	}
	return input.Kind == "image_caption" && input.Text == "" && imageReference(input.ImageURL)
}

func validTask(input TaskInput) bool {
	return input.ID >= 0 && input.Version >= 0 && (input.ID == 0 && input.Version == 0 || input.ID > 0 && input.Version > 0) && bounded(input.Title, 1, 300) && strings.TrimSpace(input.Title) != "" && validTime(input.DueAt, true)
}

func validPage(limit, offset int) bool {
	return limit >= 1 && limit <= 50 && offset >= 0 && offset <= 1000000
}

func oneOf(value string, options ...string) bool {
	for _, option := range options {
		if value == option {
			return true
		}
	}
	return false
}
