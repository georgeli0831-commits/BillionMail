// Package mailprovider sends the console's outbound mail through one HTTPS
// email API (Resend) instead of SMTP. Nothing changes until the owner saves an
// API key and allowed sender domains and switches it on. While it is on, mail
// never falls back to SMTP. Real delivery additionally needs the deployment
// ceiling BILLIONMAIL_MAIL_HTTPS_PERMITTED=true (or the legacy delivery flag)
// and the HTTPS broker. The legacy SMTP flag stays false in production.
// Bounce/complaint webhooks are not implemented. Okwhip modification, 2026-12-01.
package mailprovider

import (
	"billionmail-core/internal/service/askai"
	"billionmail-core/internal/service/brokerhttp"
	"billionmail-core/internal/service/outboundpolicy"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	Provider = "resend"
	Endpoint = "https://api.resend.com/emails"
)

var (
	ErrDisabled = errors.New("HTTPS 邮件服务尚未配置或未启用")
	ErrStorage  = errors.New("HTTPS 邮件服务配置存储不可用")

	errPostalAddress = errors.New("企业邮寄地址须为 10 至 600 个字符，可换行填写")
)

var settingsPath = func() string { return filepath.Join(askai.SUPPLIER_CONFIG_PATH, ".okwhip-mail-provider.json") }

var settingsMu sync.Mutex

var (
	keyPattern    = regexp.MustCompile(`^re_[A-Za-z0-9_]{16,200}$`)
	domainPattern = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
)

const maxDomains = 10

type saved struct {
	Enabled            bool             `json:"enabled"`
	Provider           string           `json:"provider"`
	APIKey             string           `json:"encrypted_api_key"`
	Domains            []string         `json:"domains"`
	SenderIdentities   []SenderIdentity `json:"sender_identities,omitempty"`
	DefaultSenderEmail string           `json:"default_sender_email,omitempty"`
	PostalAddress      string           `json:"postal_address,omitempty"`
	UpdatedAt          int64            `json:"updated_at"`
}

// SettingsInput is what the owner submits. An empty key keeps the stored key.
type SettingsInput struct {
	Enabled     bool
	APIKey      string
	ClearAPIKey bool
	Domains     []string
	// A nil list keeps existing identities whose domains are still allowed.
	SenderIdentities []SenderIdentity
	// Nil preserves the saved preference, and an empty string clears it.
	DefaultSenderEmail *string
	PostalAddress      *string
}

// SettingsView never contains the API key.
type SettingsView struct {
	Enabled            bool             `json:"enabled"`
	Provider           string           `json:"provider"`
	Endpoint           string           `json:"endpoint"`
	HasKey             bool             `json:"has_api_key"`
	Domains            []string         `json:"domains"`
	SenderIdentities   []SenderIdentity `json:"sender_identities"`
	DefaultSenderEmail string           `json:"default_sender_email"`
	PostalAddress      string           `json:"postal_address"`
	// Ready: the saved configuration is complete and switched on.
	Ready bool `json:"ready"`
	// BrokerReady and DeliveryEnabled are deployment facts the UI only shows.
	BrokerReady     bool `json:"broker_ready"`
	DeliveryEnabled bool `json:"delivery_enabled"`
	// HTTPSPermitted is the deployment ceiling for this provider only.
	HTTPSPermitted bool  `json:"https_permitted"`
	UpdatedAt      int64 `json:"updated_at"`
}

func readSaved() (saved, error) {
	var value saved
	path := settingsPath()
	before, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return value, nil
	}
	if err != nil || !before.Mode().IsRegular() || before.Mode().Perm() != 0600 {
		return value, ErrStorage
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err != nil {
		return value, ErrStorage
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	after, err := file.Stat()
	if err != nil || !os.SameFile(before, after) {
		return value, ErrStorage
	}
	raw, err := io.ReadAll(io.LimitReader(file, 65537))
	if err != nil || len(raw) > 65536 || json.Unmarshal(raw, &value) != nil {
		return value, ErrStorage
	}
	return value, nil
}

func writeSaved(value saved) error {
	path := settingsPath()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return ErrStorage
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return ErrStorage
	}
	if existing, err := os.Lstat(path); err == nil && !existing.Mode().IsRegular() {
		return ErrStorage
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return ErrStorage
	}
	file, err := os.CreateTemp(dir, ".okwhip-mail-provider-")
	if err != nil {
		return ErrStorage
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
		return ErrStorage
	}
	return nil
}

func normalizeDomains(input []string) ([]string, error) {
	seen := map[string]bool{}
	out := []string{}
	for _, raw := range input {
		domain := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
		if domain == "" {
			continue
		}
		if len(domain) > 253 || !domainPattern.MatchString(domain) {
			return nil, errors.New("发件域名格式无效：" + domain)
		}
		if !seen[domain] {
			seen[domain] = true
			out = append(out, domain)
		}
	}
	if len(out) > maxDomains {
		return nil, errors.New("发件域名最多 10 个")
	}
	sort.Strings(out)
	return out, nil
}

func normalizePostalAddress(input string) (string, error) {
	if len(input) > 2400 || !utf8.ValidString(input) || strings.ContainsFunc(input, func(r rune) bool {
		return unicode.IsControl(r) && r != '\r' && r != '\n'
	}) {
		return "", errPostalAddress
	}
	lines := strings.FieldsFunc(input, func(r rune) bool { return r == '\r' || r == '\n' })
	for i, line := range lines {
		lines[i] = strings.TrimSpace(line)
	}
	lines = slices.DeleteFunc(lines, func(line string) bool { return line == "" })
	address := strings.Join(lines, ", ")
	if size := utf8.RuneCountInString(address); size != 0 && (size < 10 || size > 600) {
		return "", errPostalAddress
	}
	return address, nil
}

// SaveSettings validates and stores the owner's configuration.
func SaveSettings(input SettingsInput) (SettingsView, error) {
	value, err := saveSettings(input)
	if err != nil {
		return SettingsView{}, err
	}
	return viewOf(value), nil
}

func saveSettings(input SettingsInput) (saved, error) {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	value, err := readSaved()
	if err != nil {
		return saved{}, err
	}
	domains, err := normalizeDomains(input.Domains)
	if err != nil {
		return saved{}, err
	}
	if input.SenderIdentities != nil {
		value.SenderIdentities, err = normalizeSenderIdentities(input.SenderIdentities, domains)
		if err != nil {
			return saved{}, err
		}
	} else {
		value.SenderIdentities = slices.DeleteFunc(value.SenderIdentities, func(sender SenderIdentity) bool {
			return !slices.Contains(domains, domainOf(sender.Email))
		})
	}
	if input.DefaultSenderEmail != nil {
		requested := strings.TrimSpace(*input.DefaultSenderEmail)
		value.DefaultSenderEmail = confirmedSenderEmail(value.SenderIdentities, requested, domains)
		if requested != "" && value.DefaultSenderEmail == "" {
			return saved{}, ErrSenderIdentity
		}
	} else {
		// Domain and identity changes also invalidate a previously saved default.
		value.DefaultSenderEmail = confirmedSenderEmail(value.SenderIdentities, value.DefaultSenderEmail, domains)
	}
	if input.PostalAddress != nil {
		value.PostalAddress, err = normalizePostalAddress(*input.PostalAddress)
		if err != nil {
			return saved{}, err
		}
	}
	key := strings.TrimSpace(input.APIKey)
	if key != "" && !keyPattern.MatchString(key) {
		return saved{}, errors.New("API Key 格式无效（Resend 的 Key 以 re_ 开头）")
	}
	if input.ClearAPIKey {
		value.APIKey = ""
	}
	if key != "" {
		if value.APIKey, err = askai.EncryptLocalSecret(key); err != nil {
			return saved{}, ErrStorage
		}
	}
	value.Provider, value.Domains, value.Enabled = Provider, domains, input.Enabled
	if value.Enabled && (value.APIKey == "" || len(domains) == 0) {
		return saved{}, errors.New("启用前请保存 API Key 并至少填写一个已在服务商验证的发件域名")
	}
	value.UpdatedAt = time.Now().Unix()
	if err := writeSaved(value); err != nil {
		return saved{}, err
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

func viewOf(value saved) SettingsView {
	domains := value.Domains
	if domains == nil {
		domains = []string{}
	}
	senders := value.SenderIdentities
	if senders == nil {
		senders = []SenderIdentity{}
	}
	_, cfgErr := configFromSaved(value)
	return SettingsView{Enabled: value.Enabled, Provider: Provider, Endpoint: Endpoint, HasKey: value.APIKey != "", Domains: domains,
		SenderIdentities: senders, DefaultSenderEmail: confirmedSenderEmail(senders, value.DefaultSenderEmail, domains), PostalAddress: value.PostalAddress,
		Ready: cfgErr == nil, BrokerReady: brokerhttp.Enabled(), DeliveryEnabled: outboundpolicy.Enabled(), HTTPSPermitted: outboundpolicy.HTTPSPermitted(), UpdatedAt: value.UpdatedAt}
}

// Active reports whether the owner switched HTTPS sending on. While true the
// SMTP path is never used, even when the configuration later turns invalid:
// a broken provider fails closed instead of falling back to SMTP.
func Active() bool {
	settingsMu.Lock()
	value, err := readSaved()
	settingsMu.Unlock()
	// An unreadable settings file also fails closed (no SMTP fallback).
	return err != nil || value.Enabled
}

// ownerOn is the strict owner switch used by the message-level gate: an
// unreadable file counts as off there, so queued work stays pending.
func ownerOn() bool {
	settingsMu.Lock()
	value, err := readSaved()
	settingsMu.Unlock()
	return err == nil && value.Enabled
}

func init() { outboundpolicy.SetHTTPSRoute(ownerOn) }

type config struct {
	APIKey  string
	Domains map[string]bool
}

func loadConfig() (config, error) {
	settingsMu.Lock()
	value, err := readSaved()
	settingsMu.Unlock()
	if err != nil {
		return config{}, ErrDisabled
	}
	return configFromSaved(value)
}

func configFromSaved(value saved) (config, error) {
	if !value.Enabled || value.APIKey == "" || len(value.Domains) == 0 {
		return config{}, ErrDisabled
	}
	key, err := askai.DecryptLocalSecret(value.APIKey)
	if err != nil || !keyPattern.MatchString(key) {
		return config{}, ErrDisabled
	}
	cfg := config{APIKey: key, Domains: map[string]bool{}}
	for _, domain := range value.Domains {
		cfg.Domains[domain] = true
	}
	return cfg, nil
}
