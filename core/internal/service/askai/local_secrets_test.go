package askai

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func localAIFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "core"), 0700); err != nil {
		t.Fatal(err)
	}
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(filepath.Join(root, "core")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
	t.Setenv(AIMasterKeyFileEnv, filepath.Join(root, "private", "master.key"))
	t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "true")
	return root
}

func TestLocalAIEncryptedPersistenceAndPublicRedaction(t *testing.T) {
	root := localAIFixture(t)
	for _, name := range []string{"openai", "deepseek", "qwen", "claude"} {
		secret := "synthetic-" + name + "-secret"
		if err := SetSupplierConfig(name, officialBase(name), secret); err != nil {
			t.Fatal(err)
		}
		dir, err := supplierDirectory(name, false)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(dir, "config.json"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), secret) || !strings.Contains(string(raw), "enc:v1:") {
			t.Fatal("plaintext key persisted")
		}
		info, _ := os.Stat(filepath.Join(dir, "config.json"))
		if info.Mode().Perm() != 0600 {
			t.Fatal("configuration must be private")
		}
		config, err := ReadSupplierConfig(name)
		if err != nil || config.ApiKey != secret {
			t.Fatal("saved credential did not decrypt", err)
		}
		if err = SetSupplierConfig(name, officialBase(name), ""); err != nil {
			t.Fatal(err)
		}
		config, err = ReadSupplierConfig(name)
		if err != nil || config.ApiKey != secret {
			t.Fatal("empty key erased/replaced saved credential", err)
		}
		public, err := GetSupplierConfig(name)
		if err != nil || !public.HasApiKey || public.ApiKey != "" {
			t.Fatal("public supplier must expose presence only", err)
		}
		encoded, _ := json.Marshal(public)
		if strings.Contains(string(encoded), secret) || strings.Contains(string(encoded), "encryptedApiKey") {
			t.Fatal("public API leaked credential material")
		}
	}
	info, err := os.Stat(filepath.Join(root, "private", "master.key"))
	if err != nil || info.Mode().Perm() != 0600 || info.Size() != 32 {
		t.Fatal("master key must be random 32-byte private file")
	}
	encoded, _ := json.Marshal(List())
	if strings.Contains(string(encoded), "synthetic-") || strings.Contains(string(encoded), "enc:v1:") {
		t.Fatal("supplier list leaked keys")
	}
	if err := SetSupplierConfig("openai", officialBase("deepseek"), ""); err == nil {
		t.Fatal("cross-provider key reuse accepted")
	}
}

func TestLocalAICiphertextTamperAndProfileBinding(t *testing.T) {
	localAIFixture(t)
	first, err := EncryptLocalSecret("synthetic-shared-secret")
	if err != nil {
		t.Fatal(err)
	}
	second, _ := EncryptLocalSecret("synthetic-shared-secret")
	if first == second {
		t.Fatal("GCM nonce must be fresh")
	}
	plain, err := DecryptLocalSecret(first)
	if err != nil || plain != "synthetic-shared-secret" {
		t.Fatal("shared encrypted store roundtrip failed")
	}
	if _, err := DecryptLocalSecret(first[:len(first)-2] + "xx"); err == nil {
		t.Fatal("tampered ciphertext accepted")
	}
	for _, name := range []string{"openai", "deepseek"} {
		if err := SetSupplierConfig(name, officialBase(name), "synthetic-"+name); err != nil {
			t.Fatal(err)
		}
	}
	one, _ := readSupplierDisk("openai")
	two, _ := readSupplierDisk("deepseek")
	two.EncryptedKey = one.EncryptedKey
	dir, _ := supplierDirectory("deepseek", false)
	raw, _ := json.Marshal(two)
	if err := writePrivateAIFile(filepath.Join(dir, "config.json"), raw); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadSupplierConfig("deepseek"); err == nil {
		t.Fatal("ciphertext copied across supplier identity was accepted")
	}
}

func TestLocalAIMasterAndSettingsRejectUnsafeFiles(t *testing.T) {
	root := localAIFixture(t)
	path := os.Getenv(AIMasterKeyFileEnv)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "target")
	if err := os.WriteFile(target, make([]byte, 32), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, err := EncryptLocalSecret("synthetic-secret"); err == nil {
		t.Fatal("master symlink accepted")
	}
	_ = os.Remove(path)
	if err := os.WriteFile(path, make([]byte, 32), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := EncryptLocalSecret("synthetic-secret"); err == nil {
		t.Fatal("wide master key accepted")
	}
	_ = os.Chmod(path, 0600)
	if err := SetSupplierConfig("openai", officialBase("openai"), "synthetic-key"); err != nil {
		t.Fatal(err)
	}
	dir, _ := supplierDirectory("openai", false)
	_ = os.Remove(filepath.Join(dir, "config.json"))
	if err := os.Symlink(target, filepath.Join(dir, "config.json")); err != nil {
		t.Fatal(err)
	}
	if err := SetSupplierConfig("openai", officialBase("openai"), "synthetic-key"); err == nil {
		t.Fatal("supplier config symlink accepted")
	}
	for _, id := range []string{"../bad", "a/b", "a\\b", "", "bad\n"} {
		if err := SetSupplierConfig(id, officialBase("openai"), "synthetic-key"); err == nil {
			t.Fatalf("unsafe supplier id accepted: %q", id)
		}
	}
}

func TestLocalAILegacyPlaintextReadIsPureAndExplicitSaveEncrypts(t *testing.T) {
	localAIFixture(t)
	dir, err := supplierDirectory("openai", true)
	if err != nil {
		t.Fatal(err)
	}
	legacy := Supplier{SupplierName: "OpenAI", BaseUrl: officialBase("openai"), ApiKey: "synthetic-legacy-secret", Status: true}
	raw, _ := json.Marshal(legacy)
	if err = os.WriteFile(filepath.Join(dir, "config.json"), raw, 0644); err != nil {
		t.Fatal(err)
	}
	config, err := ReadSupplierConfig("OpenAI")
	if err != nil || config.ApiKey != legacy.ApiKey {
		t.Fatal("legacy credential was lost", err)
	}
	unchanged, _ := os.ReadFile(filepath.Join(dir, "config.json"))
	if string(unchanged) != string(raw) {
		t.Fatal("legacy read unexpectedly migrated settings")
	}
	if _, err := os.Stat(os.Getenv(AIMasterKeyFileEnv)); !os.IsNotExist(err) {
		t.Fatal("legacy read created a master key")
	}
	if err := SetSupplierConfig("openai", officialBase("openai"), ""); err != nil {
		t.Fatal("explicit save failed to migrate", err)
	}
	after, _ := os.ReadFile(filepath.Join(dir, "config.json"))
	if strings.Contains(string(after), legacy.ApiKey) {
		t.Fatal("legacy plaintext not upgraded")
	}
}

func TestLocalAIProductionCustomHTTPSOriginRemainsCompatible(t *testing.T) {
	localAIFixture(t)
	t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "false")
	for _, host := range []string{"https://model.example/v1", "https://another-model.example/compatible/v1"} {
		base, err := validatedAIBase("openai", host)
		if err != nil || base != host {
			t.Fatal("nonlocal custom public HTTPS origin rejected", err)
		}
	}
	if err := SetSupplierConfig("openai", "https://model.example/v1", "synthetic-custom-key"); err != nil {
		t.Fatal(err)
	}
	config, err := ReadSupplierConfig("openai")
	if err != nil || config.BaseUrl != "https://model.example/v1" || config.ApiKey != "synthetic-custom-key" {
		t.Fatal("custom encrypted profile failed", err)
	}
	t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "true")
	if _, err := validatedAIBase("openai", "https://model.example/v1"); err == nil {
		t.Fatal("local broker accepted a nonapproved custom host")
	}
}

func TestLocalAIMissingMasterDoesNotSilentlyRotateOnRead(t *testing.T) {
	localAIFixture(t)
	ciphertext, err := EncryptLocalSecret("synthetic-credential")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(os.Getenv(AIMasterKeyFileEnv)); err != nil {
		t.Fatal(err)
	}
	if _, err = DecryptLocalSecret(ciphertext); err == nil {
		t.Fatal("missing original master must fail decryption")
	}
	if _, err = os.Lstat(os.Getenv(AIMasterKeyFileEnv)); !os.IsNotExist(err) {
		t.Fatal("decrypt must not generate a replacement master")
	}
}
