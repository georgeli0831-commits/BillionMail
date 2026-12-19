package sso

import (
	"billionmail-core/internal/service/askai"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
)

// Okwhip modification, 2026-12-01: optional sign-in is configured by the
// owner in the console (Settings > Account security). Nothing is enabled until
// every value is saved and the provider is switched on. The Google client
// secret is encrypted with the local secret key and never returned by any
// read endpoint. Deployment environment values, when present, still win.

var (
	ErrSettings        = errors.New("登录方式配置无效")
	ErrSettingsStorage = errors.New("登录方式配置存储不可用")
)

// settingsPath is a variable so tests can use an isolated directory.
var settingsPath = func() string { return filepath.Join(askai.SUPPLIER_CONFIG_PATH, ".okwhip-sso.json") }

var settingsMu sync.Mutex

type savedGoogle struct {
	Enabled  bool   `json:"enabled"`
	ClientID string `json:"client_id"`
	Secret   string `json:"encrypted_secret"`
}

type savedAccess struct {
	Enabled    bool   `json:"enabled"`
	TeamDomain string `json:"team_domain"`
	AUD        string `json:"aud"`
}

type savedSettings struct {
	Google        savedGoogle `json:"google"`
	Access        savedAccess `json:"access"`
	AllowedEmails []string    `json:"allowed_emails"`
	UpdatedAt     int64       `json:"updated_at"`
}

// SettingsInput is what the owner submits. An empty GoogleSecret keeps the
// stored secret; ClearGoogleSecret removes it (and so disables Google).
type SettingsInput struct {
	GoogleEnabled     bool
	GoogleClientID    string
	GoogleSecret      string
	ClearGoogleSecret bool
	AccessEnabled     bool
	AccessTeamDomain  string
	AccessAUD         string
	AllowedEmails     []string
}

// SettingsView never contains the client secret.
type SettingsView struct {
	Google struct {
		Source      string `json:"source"` // none | saved | deployment
		Enabled     bool   `json:"enabled"`
		ClientID    string `json:"client_id"`
		HasSecret   bool   `json:"has_secret"`
		RedirectURL string `json:"redirect_url"`
		Available   bool   `json:"available"`
	} `json:"google"`
	Access struct {
		Source     string `json:"source"`
		Enabled    bool   `json:"enabled"`
		TeamDomain string `json:"team_domain"`
		AUD        string `json:"aud"`
		LoginPath  string `json:"login_path"`
		Available  bool   `json:"available"`
	} `json:"access"`
	AllowedEmails []string `json:"allowed_emails"`
	PublicURL     string   `json:"public_url"`
	UpdatedAt     int64    `json:"updated_at"`
}

var allowedEntryPattern = regexp.MustCompile(`^(?:[a-z0-9._%+\-]{1,64}@|@)[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)

func readSaved() (savedSettings, error) {
	var value savedSettings
	path := settingsPath()
	before, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return value, nil
	}
	if err != nil || !before.Mode().IsRegular() || before.Mode().Perm() != 0600 {
		return value, ErrSettingsStorage
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err != nil {
		return value, ErrSettingsStorage
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	after, err := file.Stat()
	if err != nil || !os.SameFile(before, after) {
		return value, ErrSettingsStorage
	}
	raw, err := io.ReadAll(io.LimitReader(file, 65537))
	if err != nil || len(raw) > 65536 || json.Unmarshal(raw, &value) != nil {
		return value, ErrSettingsStorage
	}
	entries, err := normalizeAllowed(value.AllowedEmails)
	if err != nil || len(entries) != len(value.AllowedEmails) {
		return savedSettings{}, ErrSettingsStorage
	}
	value.AllowedEmails = entries
	return value, nil
}

func writeSaved(value savedSettings) error {
	path := settingsPath()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return ErrSettingsStorage
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return ErrSettingsStorage
	}
	if existing, err := os.Lstat(path); err == nil && !existing.Mode().IsRegular() {
		return ErrSettingsStorage
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return ErrSettingsStorage
	}
	file, err := os.CreateTemp(dir, ".okwhip-sso-")
	if err != nil {
		return ErrSettingsStorage
	}
	defer os.Remove(file.Name())
	if err = file.Chmod(0600); err == nil {
		_, err = file.Write(raw)
	}
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil || closeErr != nil || os.Rename(file.Name(), path) != nil {
		return ErrSettingsStorage
	}
	return nil
}

func normalizeAllowed(entries []string) ([]string, error) {
	if len(entries) > 50 {
		return nil, ErrSettings
	}
	seen := map[string]bool{}
	// A list is either shared (legacy addresses/domains), or entirely
	// provider-specific. Never fall back from a missing provider to a wildcard.
	pinned := map[string]bool{}
	shared := false
	result := []string{}
	for _, entry := range entries {
		entry = strings.ToLower(strings.TrimSpace(entry))
		if entry == "" {
			continue
		}
		address := entry
		if provider, exact, scoped := strings.Cut(entry, ":"); scoped {
			if shared || (provider != ProviderGoogle && provider != ProviderAccess) ||
				pinned[provider] || strings.HasPrefix(exact, "@") {
				return nil, ErrSettings
			}
			pinned[provider] = true
			address = exact
		} else if len(pinned) != 0 {
			return nil, ErrSettings
		} else {
			shared = true
		}
		if len(address) > 254 || !allowedEntryPattern.MatchString(address) {
			return nil, ErrSettings
		}
		if !seen[entry] {
			seen[entry] = true
			result = append(result, entry)
		}
	}
	return result, nil
}

// SaveSettings validates and stores the owner's configuration. A provider can
// only be switched on when all of its values are present and well formed.
func SaveSettings(input SettingsInput) (SettingsView, error) {
	value, err := saveSettings(input)
	if err != nil {
		return SettingsView{}, err
	}
	// viewOf reloads the providers, which takes settingsMu itself.
	return viewOf(value), nil
}

func saveSettings(input SettingsInput) (savedSettings, error) {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	value, err := readSaved()
	if err != nil {
		return savedSettings{}, err
	}
	clientID := strings.TrimSpace(input.GoogleClientID)
	if clientID != "" && !clientIDPattern.MatchString(clientID) {
		return savedSettings{}, errors.New("Google Client ID 格式无效（应以 .apps.googleusercontent.com 结尾）")
	}
	secret := strings.TrimSpace(input.GoogleSecret)
	if secret != "" && (len(secret) < 8 || len(secret) > 4096 || strings.ContainsAny(secret, "\r\n\x00 ")) {
		return savedSettings{}, errors.New("Google Client Secret 格式无效")
	}
	team := strings.ToLower(strings.TrimSpace(input.AccessTeamDomain))
	if team != "" && !teamPattern.MatchString(team) {
		return savedSettings{}, errors.New("Cloudflare Access 团队域名格式无效（应为 <团队>.cloudflareaccess.com）")
	}
	aud := strings.ToLower(strings.TrimSpace(input.AccessAUD))
	if aud != "" && !audPattern.MatchString(aud) {
		return savedSettings{}, errors.New("Cloudflare Access AUD 格式无效（应为 64 位十六进制）")
	}
	allowed, err := normalizeAllowed(input.AllowedEmails)
	if err != nil {
		return savedSettings{}, errors.New("请使用共用名单，或按登录方式各指定一个完整邮箱，不能混用")
	}
	if clientID != value.Google.ClientID && secret == "" {
		// A secret belongs to one client; never pair it with another ID.
		value.Google.Secret = ""
	}
	if input.ClearGoogleSecret {
		value.Google.Secret = ""
	}
	if secret != "" {
		encrypted, err := askai.EncryptLocalSecret(secret)
		if err != nil {
			return savedSettings{}, ErrSettingsStorage
		}
		value.Google.Secret = encrypted
	}
	value.Google.ClientID = clientID
	value.Google.Enabled = input.GoogleEnabled
	if value.Google.Enabled && (clientID == "" || value.Google.Secret == "") {
		return savedSettings{}, errors.New("启用 Google 登录前请填写 Client ID 和 Client Secret")
	}
	value.Access = savedAccess{Enabled: input.AccessEnabled, TeamDomain: team, AUD: aud}
	if value.Access.Enabled && (team == "" || aud == "") {
		return savedSettings{}, errors.New("启用 Cloudflare Access 登录前请填写团队域名和 AUD")
	}
	value.AllowedEmails = allowed
	value.UpdatedAt = now().Unix()
	if err := writeSaved(value); err != nil {
		return savedSettings{}, err
	}
	return value, nil
}

func GetSettings() (SettingsView, error) {
	settingsMu.Lock()
	value, err := readSaved()
	settingsMu.Unlock()
	if err != nil {
		return SettingsView{}, err
	}
	return viewOf(value), nil
}

func viewOf(value savedSettings) SettingsView {
	var view SettingsView
	public, _ := PublicURL()
	view.PublicURL = public
	view.UpdatedAt = value.UpdatedAt
	view.AllowedEmails = append([]string{}, value.AllowedEmails...)
	view.Google.Source, view.Access.Source = "none", "none"
	if public != "" {
		view.Google.RedirectURL = GoogleConfig{PublicURL: public}.RedirectURL()
		view.Access.LoginPath = public + "/api/okwhip/auth/cf/login"
	}
	if googleFromEnv() {
		view.Google.Source = "deployment"
		view.Google.ClientID = strings.TrimSpace(os.Getenv("BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_ID"))
		view.Google.HasSecret = strings.TrimSpace(os.Getenv("BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_SECRET_FILE")) != ""
		view.Google.Enabled = true
	} else if value.Google.ClientID != "" || value.Google.Secret != "" || value.Google.Enabled {
		view.Google.Source = "saved"
		view.Google.ClientID, view.Google.HasSecret, view.Google.Enabled = value.Google.ClientID, value.Google.Secret != "", value.Google.Enabled
	}
	if accessFromEnv() {
		view.Access.Source = "deployment"
		view.Access.TeamDomain = strings.ToLower(strings.TrimSpace(os.Getenv("BILLIONMAIL_OKWHIP_ACCESS_TEAM_DOMAIN")))
		view.Access.AUD = strings.ToLower(strings.TrimSpace(os.Getenv("BILLIONMAIL_OKWHIP_ACCESS_AUD")))
		view.Access.Enabled = true
	} else if value.Access.TeamDomain != "" || value.Access.AUD != "" || value.Access.Enabled {
		view.Access.Source = "saved"
		view.Access.TeamDomain, view.Access.AUD, view.Access.Enabled = value.Access.TeamDomain, value.Access.AUD, value.Access.Enabled
	}
	_, googleErr := LoadGoogle()
	_, accessErr := LoadAccess()
	view.Google.Available, view.Access.Available = googleErr == nil, accessErr == nil
	return view
}

// savedGoogleConfig returns the saved client when it is switched on and complete.
func savedGoogleConfig() (id, secret string, ok bool) {
	settingsMu.Lock()
	value, err := readSaved()
	settingsMu.Unlock()
	if err != nil || !value.Google.Enabled || !clientIDPattern.MatchString(value.Google.ClientID) || value.Google.Secret == "" {
		return "", "", false
	}
	plain, err := askai.DecryptLocalSecret(value.Google.Secret)
	if err != nil || len(plain) < 8 || strings.ContainsAny(plain, "\r\n\x00 ") {
		return "", "", false
	}
	return value.Google.ClientID, plain, true
}

func savedAccessConfig() (team, aud string, ok bool) {
	settingsMu.Lock()
	value, err := readSaved()
	settingsMu.Unlock()
	if err != nil || !value.Access.Enabled || !teamPattern.MatchString(value.Access.TeamDomain) || !audPattern.MatchString(value.Access.AUD) {
		return "", "", false
	}
	return value.Access.TeamDomain, value.Access.AUD, true
}

// allowedEntries is empty when no restriction is configured. A storage error
// is returned so callers fail closed instead of dropping a restriction.
func allowedEntries() ([]string, error) {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	value, err := readSaved()
	if err != nil {
		return nil, err
	}
	return value.AllowedEmails, nil
}

// Include the policy checked at the callback in the one-time ticket. No
// extra user data is needed in the login ticket. Changing the list makes
// outstanding tickets stale, including ones minted before pins were set.
func policyID(entries []string) string {
	return digest(strings.Join(entries, "\n"))
}

func policyCurrent(id string) bool {
	entries, err := allowedEntries()
	return err == nil && id == policyID(entries)
}

// checkIdentity only narrows eligibility. Account lookup still requires
// the specific, previously bound provider, issuer and subject.
func checkIdentity(provider, email string, verified bool) (string, error) {
	entries, err := allowedEntries()
	if err != nil || (provider != ProviderGoogle && provider != ProviderAccess) {
		return "", ErrInvalid
	}
	if len(entries) == 0 {
		return policyID(entries), nil
	}
	email = strings.ToLower(strings.TrimSpace(email))
	at := strings.LastIndexByte(email, '@')
	if !verified || at <= 0 || strings.Contains(email, ":") {
		return "", ErrNotAllowed
	}
	for _, entry := range entries {
		if name, address, scoped := strings.Cut(entry, ":"); scoped {
			if name == provider && address == email {
				return policyID(entries), nil
			}
		} else if entry == email || (strings.HasPrefix(entry, "@") && entry == email[at:]) {
			return policyID(entries), nil
		}
	}
	return "", ErrNotAllowed
}

var ErrNotAllowed = errors.New("该第三方身份不在允许登录的名单中")

func emailVerified(value any) bool {
	switch v := value.(type) {
	case bool:
		return v
	case string:
		return v == "true"
	}
	return false
}
