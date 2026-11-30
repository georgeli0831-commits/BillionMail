package sourcingsearch

import (
	"billionmail-core/internal/service/askai"
	"billionmail-core/internal/service/brokerhttp"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

var localConfigLock sync.Mutex
var errLocalConfig = errors.New("local search configuration unavailable")

type localSearchFile struct {
	Enabled bool   `json:"enabled"`
	Key     string `json:"encrypted_key"`
}
type LocalSearchState struct {
	Provider               string `json:"provider"`
	Enabled                bool   `json:"enabled"`
	HasAPIKey              bool   `json:"hasApiKey"`
	StorageRightsConfirmed bool   `json:"storageRightsConfirmed"`
	Status                 string `json:"status"`
}

func localSearchPath() string { return filepath.Join(askai.SUPPLIER_CONFIG_PATH, ".local-search.json") }

func readLocalSearch() (localSearchFile, error) {
	var value localSearchFile
	path := localSearchPath()
	before, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return value, nil
	}
	if err != nil || !before.Mode().IsRegular() || before.Mode().Perm() != 0600 {
		return value, errLocalConfig
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err != nil {
		return value, errLocalConfig
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	after, err := f.Stat()
	if err != nil || !os.SameFile(before, after) {
		return value, errLocalConfig
	}
	raw, err := io.ReadAll(io.LimitReader(f, 16385))
	if err != nil || len(raw) > 16384 {
		return value, errLocalConfig
	}
	if json.Unmarshal(raw, &value) != nil {
		return value, errLocalConfig
	}
	return value, nil
}

func localBraveConfig() (BraveConfig, error) {
	localConfigLock.Lock()
	defer localConfigLock.Unlock()
	value, err := readLocalSearch()
	if err != nil {
		return BraveConfig{}, err
	}
	key := ""
	if value.Key != "" {
		key, err = askai.DecryptLocalSecret(value.Key)
		if err != nil {
			return BraveConfig{}, errLocalConfig
		}
	}
	return BraveConfig{Enabled: value.Enabled, APIKey: key, StorageRightsConfirmed: localStorageRights()}, nil
}

// Storage entitlement is operator configuration after written plan/date review,
// never a browser-supplied value or a legacy supplier-file checkbox.
func localStorageRights() bool {
	return os.Getenv("BILLIONMAIL_OKWHIP_SEARCH_BRAVE_STORAGE_RIGHTS_CONFIRMED") == "true"
}

func GetLocalSearchConfig() (LocalSearchState, error) {
	if !brokerhttp.Enabled() {
		return LocalSearchState{}, errLocalConfig
	}
	value, err := localBraveConfig()
	if err != nil {
		return LocalSearchState{}, err
	}
	status := NewBraveClient(value, nil).Status()
	return LocalSearchState{Provider: "brave", Enabled: value.Enabled, HasAPIKey: value.APIKey != "", StorageRightsConfirmed: value.StorageRightsConfirmed, Status: status.State}, nil
}

// Save does no networking. An empty key preserves the existing encrypted key.
func SetLocalSearchConfig(enabled bool, key string) (LocalSearchState, error) {
	if !brokerhttp.Enabled() || len(key) > 4096 || strings.ContainsAny(key, "\r\n\x00") {
		return LocalSearchState{}, errLocalConfig
	}
	localConfigLock.Lock()
	defer localConfigLock.Unlock()
	value, err := readLocalSearch()
	if err != nil {
		return LocalSearchState{}, err
	}
	if strings.TrimSpace(key) != "" {
		value.Key, err = askai.EncryptLocalSecret(strings.TrimSpace(key))
		if err != nil {
			return LocalSearchState{}, errLocalConfig
		}
	}
	value.Enabled = enabled
	if enabled && value.Key == "" {
		return LocalSearchState{}, errors.New("请先填写搜索 API Key")
	}
	path := localSearchPath()
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return LocalSearchState{}, errLocalConfig
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0700 {
		return LocalSearchState{}, errLocalConfig
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return LocalSearchState{}, errLocalConfig
	}
	f, err := os.CreateTemp(dir, ".search-private-")
	if err != nil {
		return LocalSearchState{}, errLocalConfig
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(raw)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return LocalSearchState{}, errLocalConfig
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return LocalSearchState{}, errLocalConfig
	}
	state := "not_configured"
	rights := localStorageRights()
	if enabled && value.Key != "" {
		state = "storage_rights_required"
		if rights {
			state = "configured"
		}
	}
	return LocalSearchState{Provider: "brave", Enabled: enabled, HasAPIKey: value.Key != "", StorageRightsConfirmed: rights, Status: state}, nil
}
