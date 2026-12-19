// Package sso adds optional Google OIDC and Cloudflare Access entry points to
// the original account/RBAC session. Neither provider creates accounts: a
// third-party subject must be explicitly bound to an existing account by a
// signed-in administrator. Unconfigured providers are disabled, never faked.
// Okwhip modification, 2026-11-30.
package sso

import (
	"errors"
	"net/url"
	"os"
	"regexp"
	"strings"
)

var (
	ErrDisabled = errors.New("该登录方式尚未配置")
	ErrInvalid  = errors.New("登录凭证无效或已过期")
	ErrNotBound = errors.New("该第三方身份尚未绑定到任何后台账号")
)

const (
	ProviderGoogle = "google"
	ProviderAccess = "cloudflare_access"
)

// Google endpoints are fixed. Tests replace them with an isolated fixture.
var googleEndpoints = struct {
	Auth, Token, JWKS string
	Issuers           []string
}{
	Auth:    "https://accounts.google.com/o/oauth2/v2/auth",
	Token:   "https://oauth2.googleapis.com/token",
	JWKS:    "https://www.googleapis.com/oauth2/v3/certs",
	Issuers: []string{"https://accounts.google.com", "accounts.google.com"},
}

// accessBase lets tests point the Access issuer/JWKS at a fixture; production
// always derives https://<team>.cloudflareaccess.com.
var accessBase = func(team string) string { return "https://" + team }

type GoogleConfig struct {
	ClientID     string
	ClientSecret string
	PublicURL    string
}

func (c GoogleConfig) RedirectURL() string {
	return c.PublicURL + "/api/okwhip/auth/google/callback"
}

type AccessConfig struct {
	TeamDomain string
	AUD        string
}

func (c AccessConfig) Issuer() string { return accessBase(c.TeamDomain) }
func (c AccessConfig) JWKS() string   { return accessBase(c.TeamDomain) + "/cdn-cgi/access/certs" }

var (
	clientIDPattern = regexp.MustCompile(`^[0-9]{6,30}-[a-z0-9]{10,64}\.apps\.googleusercontent\.com$`)
	teamPattern     = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.cloudflareaccess\.com$`)
	audPattern      = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// PublicURL is the browser origin of this console, e.g. the Access-protected
// hostname or http://127.0.0.1:4361 for the local profile.
func PublicURL() (string, error) {
	raw := strings.TrimRight(strings.TrimSpace(os.Getenv("BILLIONMAIL_OKWHIP_PUBLIC_URL")), "/")
	u, err := url.Parse(raw)
	if raw == "" || err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || u.Hostname() == "" {
		return "", ErrDisabled
	}
	if u.Scheme == "https" {
		return u.Scheme + "://" + u.Host, nil
	}
	if u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost") {
		return u.Scheme + "://" + u.Host, nil
	}
	return "", ErrDisabled
}

func googleFromEnv() bool {
	return strings.TrimSpace(os.Getenv("BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_ID")) != "" || strings.TrimSpace(os.Getenv("BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_SECRET_FILE")) != ""
}

func accessFromEnv() bool {
	return strings.TrimSpace(os.Getenv("BILLIONMAIL_OKWHIP_ACCESS_TEAM_DOMAIN")) != "" || strings.TrimSpace(os.Getenv("BILLIONMAIL_OKWHIP_ACCESS_AUD")) != ""
}

// LoadGoogle returns ErrDisabled unless every value is present and well formed.
// Deployment values (client ID plus a root-owned secret file) win; otherwise
// the owner's saved console settings are used once switched on. Unconfigured
// means disabled, never permanently switched off by the deploy profile.
func LoadGoogle() (GoogleConfig, error) {
	public, err := PublicURL()
	if err != nil {
		return GoogleConfig{}, err
	}
	if googleFromEnv() {
		id := strings.TrimSpace(os.Getenv("BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_ID"))
		path := strings.TrimSpace(os.Getenv("BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_SECRET_FILE"))
		if id == "" || path == "" || !clientIDPattern.MatchString(id) {
			return GoogleConfig{}, ErrDisabled
		}
		secret, err := readSecretFile(path)
		if err != nil {
			return GoogleConfig{}, ErrDisabled
		}
		return GoogleConfig{ClientID: id, ClientSecret: secret, PublicURL: public}, nil
	}
	id, secret, ok := savedGoogleConfig()
	if !ok {
		return GoogleConfig{}, ErrDisabled
	}
	return GoogleConfig{ClientID: id, ClientSecret: secret, PublicURL: public}, nil
}

func LoadAccess() (AccessConfig, error) {
	// The public URL is required so the HTTP layer can reject foreign origins.
	if _, err := PublicURL(); err != nil {
		return AccessConfig{}, err
	}
	if accessFromEnv() {
		team := strings.ToLower(strings.TrimSpace(os.Getenv("BILLIONMAIL_OKWHIP_ACCESS_TEAM_DOMAIN")))
		aud := strings.ToLower(strings.TrimSpace(os.Getenv("BILLIONMAIL_OKWHIP_ACCESS_AUD")))
		if !teamPattern.MatchString(team) || !audPattern.MatchString(aud) {
			return AccessConfig{}, ErrDisabled
		}
		return AccessConfig{TeamDomain: team, AUD: aud}, nil
	}
	team, aud, ok := savedAccessConfig()
	if !ok {
		return AccessConfig{}, ErrDisabled
	}
	return AccessConfig{TeamDomain: team, AUD: aud}, nil
}

func readSecretFile(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() < 8 || info.Size() > 4096 {
		return "", ErrDisabled
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", ErrDisabled
	}
	value := strings.TrimSpace(string(raw))
	if len(value) < 8 || strings.ContainsAny(value, "\r\n\x00 ") {
		return "", ErrDisabled
	}
	return value, nil
}

// Methods reports only availability, never configuration values.
type Methods struct {
	Password bool `json:"password"`
	Google   bool `json:"google"`
	Access   bool `json:"access"`
}

func Available() Methods {
	entries, err := allowedEntries()
	if err != nil {
		return Methods{Password: true}
	}
	_, googleErr := LoadGoogle()
	_, accessErr := LoadAccess()
	m := Methods{Password: true, Google: googleErr == nil, Access: accessErr == nil}
	// Normalized pins only allow one entry per provider. A single tagged
	// entry explicitly closes the other method, even when configured.
	if len(entries) == 1 {
		if name, _, pinned := strings.Cut(entries[0], ":"); pinned {
			m.Google = m.Google && name == ProviderGoogle
			m.Access = m.Access && name == ProviderAccess
		}
	}
	return m
}
