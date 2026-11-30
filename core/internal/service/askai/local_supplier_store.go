package askai

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

var supplierIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
var supplierStoreMu sync.Mutex

type supplierDisk struct {
	Supplier
	EncryptedKey string `json:"encryptedApiKey,omitempty"`
}

func canonicalSupplier(name string) string {
	switch strings.ToLower(name) {
	case "openai", "deepseek", "qwen":
		return strings.ToLower(name)
	case "claude", "anthropic":
		return "claude"
	}
	return name
}

func supplierDirectory(name string, create bool) (string, error) {
	name = canonicalSupplier(name)
	if !supplierIDPattern.MatchString(name) {
		return "", errors.New("供应商标识无效")
	}
	root := filepath.Clean(SUPPLIER_CONFIG_PATH)
	if create {
		if err := os.MkdirAll(root, 0700); err != nil {
			return "", errLocalSecret
		}
	}
	info, err := os.Lstat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode().Perm()&0022 != 0 {
		return "", errLocalSecret
	}
	dir := filepath.Join(root, name)
	if _, err = os.Lstat(dir); os.IsNotExist(err) {
		legacy := map[string]string{"openai": "OpenAI", "deepseek": "DeepSeek", "claude": "Anthropic", "qwen": "Qwen"}[name]
		if legacy != "" {
			if _, legacyErr := os.Lstat(filepath.Join(root, legacy)); legacyErr == nil {
				dir = filepath.Join(root, legacy)
			}
		}
	}
	if create {
		if err = os.MkdirAll(dir, 0700); err != nil {
			return "", errLocalSecret
		}
	}
	info, err = os.Lstat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode().Perm()&0022 != 0 {
		return "", errLocalSecret
	}
	return dir, nil
}

// SupplierSettingsDirectory resolves a validated existing profile, including
// legacy directory spelling. It does not create settings or read credentials.
func SupplierSettingsDirectory(name string) (string, error) { return supplierDirectory(name, false) }

func readSupplierDisk(name string) (supplierDisk, error) {
	var stored supplierDisk
	dir, err := supplierDirectory(name, false)
	if err != nil {
		return stored, err
	}
	raw, err := privateRegularRead(filepath.Join(dir, "config.json"), 64<<10, false)
	if err != nil {
		return stored, err
	}
	if json.Unmarshal(raw, &stored) != nil {
		return stored, errors.New("供应商配置格式无效")
	}
	stored.SupplierName = canonicalSupplier(name)
	stored.HasApiKey = stored.ApiKey != "" || stored.EncryptedKey != ""
	return stored, nil
}

func supplierMetadata(name string) (*Supplier, error) {
	stored, err := readSupplierDisk(name)
	if os.IsNotExist(err) {
		if base := officialBase(canonicalSupplier(name)); base != "" {
			return &Supplier{SupplierName: canonicalSupplier(name), SupplierTitle: map[string]string{"openai": "OpenAI", "deepseek": "DeepSeek", "qwen": "千问 Qwen", "claude": "Claude"}[canonicalSupplier(name)], BaseUrl: base, Status: false}, nil
		}
	}
	if err != nil {
		return nil, err
	}
	stored.ApiKey = ""
	if !stored.HasApiKey || stored.BaseUrl == "" {
		stored.Status = false
	}
	return &stored.Supplier, nil
}

func writeSupplierDisk(name string, config Supplier) error {
	supplierStoreMu.Lock()
	defer supplierStoreMu.Unlock()
	name = canonicalSupplier(name)
	if !supplierIDPattern.MatchString(name) {
		return errors.New("供应商标识无效")
	}
	base, err := validatedAIBase(name, config.BaseUrl)
	if err != nil {
		return err
	}
	old, readErr := readSupplierDisk(name)
	if readErr != nil && !os.IsNotExist(readErr) {
		return errLocalSecret
	}
	if config.ApiKey == "" && old.HasApiKey && old.BaseUrl != "" && base != strings.TrimRight(old.BaseUrl, "/") {
		return errors.New("更换 API 地址时请重新填写该供应商的 Key")
	}
	stored := supplierDisk{Supplier: config}
	stored.SupplierName = name
	stored.BaseUrl = base
	if config.ApiKey != "" {
		stored.EncryptedKey, err = EncryptLocalSecret(name + ":" + config.ApiKey)
	} else if old.EncryptedKey != "" {
		stored.EncryptedKey = old.EncryptedKey
	} else if old.ApiKey != "" {
		stored.EncryptedKey, err = EncryptLocalSecret(name + ":" + old.ApiKey)
	}
	if err != nil {
		return err
	}
	stored.ApiKey = ""
	stored.HasApiKey = stored.EncryptedKey != ""
	dir, err := supplierDirectory(name, true)
	if err != nil {
		return errLocalSecret
	}
	if info, e := os.Lstat(filepath.Join(dir, "config.json")); e == nil && !info.Mode().IsRegular() {
		return errLocalSecret
	}
	raw, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return errLocalSecret
	}
	return writePrivateAIFile(filepath.Join(dir, "config.json"), raw)
}

func writePrivateAIFile(path string, raw []byte) error {
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return errLocalSecret
	} else if err != nil && !os.IsNotExist(err) {
		return errLocalSecret
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".ai-settings-")
	if err != nil {
		return errLocalSecret
	}
	defer os.Remove(file.Name())
	if err = file.Chmod(0600); err == nil {
		_, err = file.Write(raw)
	}
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		return errLocalSecret
	}
	if err = os.Rename(file.Name(), path); err != nil {
		return errLocalSecret
	}
	return nil
}

func readDecryptedSupplier(name string) (*Supplier, error) {
	stored, err := readSupplierDisk(name)
	if err != nil {
		return nil, err
	}
	// Reads, including U5 metadata, never migrate settings or create a master
	// key. Legacy plaintext is encrypted only on an explicit configuration save.
	if stored.EncryptedKey != "" {
		plain, err := DecryptLocalSecret(stored.EncryptedKey)
		prefix := canonicalSupplier(name) + ":"
		if err != nil || !strings.HasPrefix(plain, prefix) {
			return nil, errLocalSecret
		}
		stored.ApiKey = strings.TrimPrefix(plain, prefix)
	}
	return &stored.Supplier, nil
}
