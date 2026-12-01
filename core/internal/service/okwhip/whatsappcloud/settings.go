// Package whatsappcloud connects the manual WhatsApp workspace to the official
// WhatsApp Business Cloud API: owner configuration, a signed webhook inbox with
// delivery statuses, and one explicit manual text send inside the 24-hour
// customer service window. Nothing is received or sent until the owner saves a
// complete configuration and switches it on; sending has its own switch.
// Templates, media download, Embedded Signup and calling are not implemented.
// Okwhip modification, 2026-12-01.
package whatsappcloud

import (
	"billionmail-core/internal/service/askai"
	"billionmail-core/internal/service/okwhip/sso"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

// GraphVersion is pinned from Meta's official changelog (Graph API v26.0,
// released 2026-07-29). The broker allows exactly this version.
const GraphVersion = "v26.0"

const WebhookPath = "/api/okwhip/whatsapp/webhook"

var (
	ErrDisabled = errors.New("WhatsApp 官方接口尚未配置或未启用")
	ErrSettings = errors.New("WhatsApp 官方接口配置无效")
	ErrStorage  = errors.New("WhatsApp 官方接口配置存储不可用")
)

var settingsPath = func() string { return filepath.Join(askai.SUPPLIER_CONFIG_PATH, ".okwhip-whatsapp-cloud.json") }

var settingsMu sync.Mutex

var (
	idPattern     = regexp.MustCompile(`^[0-9]{5,20}$`)
	tokenPattern  = regexp.MustCompile(`^[A-Za-z0-9._-]{20,1000}$`)
	secretPattern = regexp.MustCompile(`^[A-Za-z0-9]{16,128}$`)
)

type saved struct {
	Enabled       bool   `json:"enabled"`
	SendEnabled   bool   `json:"send_enabled"`
	PhoneNumberID string `json:"phone_number_id"`
	WABAID        string `json:"waba_id"`
	AccessToken   string `json:"encrypted_access_token"`
	AppSecret     string `json:"encrypted_app_secret"`
	VerifyToken   string `json:"encrypted_verify_token"`
	UpdatedAt     int64  `json:"updated_at"`
}

// SettingsInput is what the owner submits. Empty secrets keep the stored value.
type SettingsInput struct {
	Enabled               bool
	SendEnabled           bool
	PhoneNumberID         string
	WABAID                string
	AccessToken           string
	AppSecret             string
	ClearAccessToken      bool
	RegenerateVerifyToken bool
}

// SettingsView never contains the access token, app secret or verify token.
type SettingsView struct {
	Enabled        bool   `json:"enabled"`
	SendEnabled    bool   `json:"send_enabled"`
	PhoneNumberID  string `json:"phone_number_id"`
	WABAID         string `json:"waba_id"`
	HasAccessToken bool   `json:"has_access_token"`
	HasAppSecret   bool   `json:"has_app_secret"`
	HasVerifyToken bool   `json:"has_verify_token"`
	WebhookURL     string `json:"webhook_url"`
	GraphVersion   string `json:"graph_version"`
	ReceiveReady   bool   `json:"receive_ready"`
	SendReady      bool   `json:"send_ready"`
	UpdatedAt      int64  `json:"updated_at"`
	// VerifyToken is filled only in the save response that generated it.
	VerifyToken string `json:"verify_token,omitempty"`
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
	file, err := os.CreateTemp(dir, ".okwhip-whatsapp-")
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

func newVerifyToken() (string, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", ErrStorage
	}
	return hex.EncodeToString(raw), nil
}

// SaveSettings validates and stores the owner's configuration. Receiving can
// only be switched on with the IDs, app secret and verify token present;
// sending additionally needs the access token.
func SaveSettings(input SettingsInput) (SettingsView, error) {
	value, generated, err := saveSettings(input)
	if err != nil {
		return SettingsView{}, err
	}
	view := viewOf(value)
	view.VerifyToken = generated
	return view, nil
}

func saveSettings(input SettingsInput) (saved, string, error) {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	value, err := readSaved()
	if err != nil {
		return saved{}, "", err
	}
	phone, waba := strings.TrimSpace(input.PhoneNumberID), strings.TrimSpace(input.WABAID)
	if phone != "" && !idPattern.MatchString(phone) {
		return saved{}, "", errors.New("Phone Number ID 格式无效（应为 5–20 位数字）")
	}
	if waba != "" && !idPattern.MatchString(waba) {
		return saved{}, "", errors.New("WhatsApp Business Account ID 格式无效（应为 5–20 位数字）")
	}
	token, secret := strings.TrimSpace(input.AccessToken), strings.TrimSpace(input.AppSecret)
	if token != "" && !tokenPattern.MatchString(token) {
		return saved{}, "", errors.New("访问令牌格式无效")
	}
	if secret != "" && !secretPattern.MatchString(secret) {
		return saved{}, "", errors.New("App Secret 格式无效")
	}
	if (phone != value.PhoneNumberID || waba != value.WABAID) && token == "" {
		// A token is issued for one business account; never pair it with another.
		value.AccessToken = ""
	}
	if input.ClearAccessToken {
		value.AccessToken = ""
	}
	if token != "" {
		if value.AccessToken, err = askai.EncryptLocalSecret(token); err != nil {
			return saved{}, "", ErrStorage
		}
	}
	if secret != "" {
		if value.AppSecret, err = askai.EncryptLocalSecret(secret); err != nil {
			return saved{}, "", ErrStorage
		}
	}
	generated := ""
	if value.VerifyToken == "" || input.RegenerateVerifyToken {
		if generated, err = newVerifyToken(); err != nil {
			return saved{}, "", err
		}
		if value.VerifyToken, err = askai.EncryptLocalSecret(generated); err != nil {
			return saved{}, "", ErrStorage
		}
	}
	value.PhoneNumberID, value.WABAID = phone, waba
	value.Enabled, value.SendEnabled = input.Enabled, input.SendEnabled
	if value.Enabled && (phone == "" || waba == "" || value.AppSecret == "") {
		return saved{}, "", errors.New("启用前请填写 Phone Number ID、WhatsApp Business Account ID 和 App Secret")
	}
	if value.SendEnabled && (!value.Enabled || value.AccessToken == "") {
		return saved{}, "", errors.New("允许真实发送前请先启用接收并保存访问令牌")
	}
	value.UpdatedAt = time.Now().Unix()
	if err := writeSaved(value); err != nil {
		return saved{}, "", err
	}
	return value, generated, nil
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
	view := SettingsView{Enabled: value.Enabled, SendEnabled: value.SendEnabled, PhoneNumberID: value.PhoneNumberID, WABAID: value.WABAID,
		HasAccessToken: value.AccessToken != "", HasAppSecret: value.AppSecret != "", HasVerifyToken: value.VerifyToken != "",
		GraphVersion: GraphVersion, UpdatedAt: value.UpdatedAt}
	if public, err := sso.PublicURL(); err == nil {
		view.WebhookURL = public + WebhookPath
	}
	_, receiveErr := receiveConfig()
	_, sendErr := sendConfig()
	view.ReceiveReady, view.SendReady = receiveErr == nil, sendErr == nil
	return view
}

type config struct {
	PhoneNumberID, WABAID  string
	AppSecret, VerifyToken string
	AccessToken            string
}

// receiveConfig returns the decrypted receive configuration when switched on.
func receiveConfig() (config, error) {
	settingsMu.Lock()
	value, err := readSaved()
	settingsMu.Unlock()
	if err != nil || !value.Enabled || !idPattern.MatchString(value.PhoneNumberID) || !idPattern.MatchString(value.WABAID) || value.AppSecret == "" || value.VerifyToken == "" {
		return config{}, ErrDisabled
	}
	secret, err := askai.DecryptLocalSecret(value.AppSecret)
	if err != nil || !secretPattern.MatchString(secret) {
		return config{}, ErrDisabled
	}
	verify, err := askai.DecryptLocalSecret(value.VerifyToken)
	if err != nil || len(verify) != 48 {
		return config{}, ErrDisabled
	}
	cfg := config{PhoneNumberID: value.PhoneNumberID, WABAID: value.WABAID, AppSecret: secret, VerifyToken: verify}
	if value.SendEnabled && value.AccessToken != "" {
		if token, err := askai.DecryptLocalSecret(value.AccessToken); err == nil && tokenPattern.MatchString(token) {
			cfg.AccessToken = token
		}
	}
	return cfg, nil
}

func sendConfig() (config, error) {
	cfg, err := receiveConfig()
	if err != nil || cfg.AccessToken == "" {
		return config{}, ErrDisabled
	}
	return cfg, nil
}
