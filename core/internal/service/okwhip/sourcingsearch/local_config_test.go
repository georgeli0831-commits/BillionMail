package sourcingsearch

import (
	"billionmail-core/internal/service/askai"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalSearchPrivatePersistenceAndEmptyKey(t *testing.T) {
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
	t.Setenv(askai.AIMasterKeyFileEnv, filepath.Join(root, "private", "master"))
	t.Setenv("BILLIONMAIL_OKWHIP_SEARCH_BRAVE_STORAGE_RIGHTS_CONFIRMED", "false")
	state, err := SetLocalSearchConfig(true, "synthetic-brave-private")
	if err != nil || !state.HasAPIKey || !state.Enabled || state.StorageRightsConfirmed {
		t.Fatal(state, err)
	}
	raw, err := os.ReadFile(localSearchPath())
	if err != nil || strings.Contains(string(raw), "synthetic-brave-private") || !strings.Contains(string(raw), "enc:v1:") {
		t.Fatal("search key was not encrypted", err)
	}
	info, _ := os.Stat(localSearchPath())
	if info.Mode().Perm() != 0600 {
		t.Fatal("search config not private")
	}
	// A legacy browser checkbox must never grant storage rights.
	var old map[string]any
	json.Unmarshal(raw, &old)
	old["storage_rights_confirmed"] = true
	legacy, _ := json.Marshal(old)
	os.WriteFile(localSearchPath(), legacy, 0600)
	state, err = SetLocalSearchConfig(false, "")
	if err != nil || !state.HasAPIKey || state.Enabled {
		t.Fatal("empty key/state semantics changed", state, err)
	}
	value, err := localBraveConfig()
	if err != nil || value.APIKey != "synthetic-brave-private" || value.StorageRightsConfirmed {
		t.Fatal("reloaded key not retained", err)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_SEARCH_BRAVE_STORAGE_RIGHTS_CONFIRMED", "true")
	public, err := GetLocalSearchConfig()
	if err != nil || !public.StorageRightsConfirmed {
		t.Fatal("operator entitlement not reflected", err)
	}
	encoded, _ := json.Marshal(public)
	if err != nil || strings.Contains(string(encoded), "synthetic-brave-private") || strings.Contains(string(encoded), "enc:v1:") {
		t.Fatal("search status leaked credential", err)
	}
	os.Remove(localSearchPath())
	target := filepath.Join(root, "foreign")
	os.WriteFile(target, []byte("foreign"), 0600)
	os.Symlink(target, localSearchPath())
	if _, err = SetLocalSearchConfig(true, "synthetic-new"); err == nil {
		t.Fatal("search config symlink accepted")
	}
	foreign, _ := os.ReadFile(target)
	if string(foreign) != "foreign" {
		t.Fatal("foreign target changed")
	}
}
