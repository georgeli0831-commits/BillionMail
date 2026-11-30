package sourcingsearch

import (
	"billionmail-core/internal/service/askai"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func localProviderFixture(t *testing.T) string {
	t.Helper()
	enabledSearch(t)
	root := t.TempDir()
	work := filepath.Join(root, "core")
	if err := os.Mkdir(work, 0700); err != nil {
		t.Fatal(err)
	}
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(work); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(previous) })
	t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_SEARCH_BRAVE_STORAGE_RIGHTS_CONFIRMED", "false")
	master := filepath.Join(root, "secret", "master")
	t.Setenv(askai.AIMasterKeyFileEnv, master)
	return master
}

func TestLocalProvidersPrivateSeparateKeysDefaultsAndBlankRetention(t *testing.T) {
	master := localProviderFixture(t)
	for _, provider := range []string{"brave", "serper", "tavily", "exa", "hunter"} {
		state, err := GetLocalSearchConfig(provider)
		if err != nil || state.Provider != provider || state.Enabled || state.HasAPIKey {
			t.Fatal("new provider not disabled", provider, state, err)
		}
	}
	if _, err := os.Stat(master); !os.IsNotExist(err) {
		t.Fatal("metadata created master")
	}
	for _, provider := range []string{"brave", "serper", "tavily", "exa", "hunter"} {
		key := "synthetic-private-" + provider
		state, err := SetLocalSearchConfig(true, key, provider)
		if err != nil || !state.HasAPIKey || !state.Enabled || state.StorageRightsConfirmed {
			t.Fatal(provider, state, err)
		}
		path := localProviderPath(provider)
		raw, err := os.ReadFile(path)
		if err != nil || strings.Contains(string(raw), key) || !strings.Contains(string(raw), "enc:v1:") {
			t.Fatal("unencrypted search config", provider, err)
		}
		mode, _ := os.Stat(path)
		if mode.Mode().Perm() != 0600 {
			t.Fatal("config mode wide")
		}
		state, err = SetLocalSearchConfig(false, "", provider)
		if err != nil || !state.HasAPIKey || state.Enabled {
			t.Fatal("blank failed to preserve", provider, err)
		}
		enabled, saved, err := localProviderCredential(provider)
		if err != nil || enabled || saved != key {
			t.Fatal("wrong provider key", provider, err)
		}
		public, err := GetLocalSearchConfig(provider)
		encoded, _ := json.Marshal(public)
		if err != nil || strings.Contains(string(encoded), key) || strings.Contains(string(encoded), "enc:v1:") {
			t.Fatal("key leaked", provider, err)
		}
	}
	if localProviderPath("brave") != localSearchPath() {
		t.Fatal("legacy Brave file changed")
	}
}

func TestLocalProvidersCiphertextBindingAndUnsafeStorageRefused(t *testing.T) {
	localProviderFixture(t)
	for _, provider := range []string{"serper", "tavily"} {
		if _, err := SetLocalSearchConfig(true, "synthetic-"+provider, provider); err != nil {
			t.Fatal(err)
		}
	}
	raw, _ := os.ReadFile(localProviderPath("serper"))
	if err := os.WriteFile(localProviderPath("tavily"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := GetLocalSearchConfig("tavily"); err == nil {
		t.Fatal("cross provider ciphertext accepted")
	}
	target := filepath.Join(t.TempDir(), "foreign")
	os.WriteFile(target, []byte("unchanged"), 0600)
	if err := os.Symlink(target, localProviderPath("hunter")); err != nil {
		t.Fatal(err)
	}
	if _, err := SetLocalSearchConfig(true, "synthetic-new", "hunter"); err == nil {
		t.Fatal("symlink accepted")
	}
	after, _ := os.ReadFile(target)
	if string(after) != "unchanged" {
		t.Fatal("foreign file changed")
	}
	os.Chmod(localProviderPath("serper"), 0644)
	if _, err := GetLocalSearchConfig("serper"); err == nil {
		t.Fatal("wide config accepted")
	}
	if _, err := GetLocalSearchConfig("../serper"); err == nil {
		t.Fatal("provider path input accepted")
	}
}
