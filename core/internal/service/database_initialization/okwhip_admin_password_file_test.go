package database_initialization

import (
	"os"
	"path/filepath"
	"testing"
)

// Synthetic values only; no real credential appears in tests.
func TestReadAdminPasswordFileKeepsOwnerFormat(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string, mode os.FileMode) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	for name, c := range map[string]struct{ content, want string }{
		"short":   {"abc", "abc"},
		"symbols": {"p@ss w=rd $x \"q\" 'y' #z\\\n", "p@ss w=rd $x \"q\" 'y' #z\\"},
		"crlf":    {"Synthetic-1\r\n", "Synthetic-1"},
		"unicode": {"密码Synthetic", "密码Synthetic"},
		"spaces":  {"  lead and trail  ", "  lead and trail  "},
	} {
		got, err := ReadAdminPasswordFile(write(name, c.content, 0o600))
		if err != nil || got != c.want {
			t.Fatalf("%s: got %q, %v", name, got, err)
		}
	}
	for name, c := range map[string]struct {
		content string
		mode    os.FileMode
	}{
		"group readable": {"abc", 0o640},
		"empty":          {"", 0o600},
		"only newline":   {"\n", 0o600},
		"two lines":      {"a\nb", 0o600},
		"too long":       {string(make([]byte, 73)), 0o600},
	} {
		if _, err := ReadAdminPasswordFile(write(name, c.content, c.mode)); err == nil {
			t.Fatalf("%s: expected refusal", name)
		}
	}
	if _, err := ReadAdminPasswordFile(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing file must refuse")
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(write("target", "abc", 0o600), link); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadAdminPasswordFile(link); err == nil {
		t.Fatal("symlink must refuse")
	}
}
