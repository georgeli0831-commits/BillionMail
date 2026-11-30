package relay

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"billionmail-core/internal/model/entity"
)

func privateMapFixture(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	if err := os.Mkdir(filepath.Join(directory, "conf"), 0700); err != nil {
		t.Fatal(err)
	}
	return directory
}

func requirePrivateMap(t *testing.T, path string) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		t.Fatalf("map must be a regular 0600 file: %s (%v)", filepath.Base(path), err)
	}
}

func TestPrivatePostmapExistingDatabaseBeforeCredentialReplacement(t *testing.T) {
	for _, name := range []string{"sasl_passwd", "sasl_passwd_primary"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(privateMapFixture(t), "conf", name)
			for _, target := range []string{path, path + ".db"} {
				if err := os.WriteFile(target, []byte("old synthetic credentials"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			if err := writePrivateSMTPFile(path, "new synthetic credentials"); err != nil {
				t.Fatal(err)
			}
			requirePrivateMap(t, path)
			requirePrivateMap(t, path+".db")
			oldDatabase, _ := os.ReadFile(path + ".db")
			if string(oldDatabase) != "old synthetic credentials" {
				t.Fatal("preflight must not regenerate indexed data")
			}
		})
	}
}

func TestPrivatePostmapRejectsSymlinksAndNonregularTargets(t *testing.T) {
	for _, suffix := range []string{"", ".db"} {
		for _, kind := range []string{"symlink", "directory", "fifo"} {
			t.Run(kind+suffix, func(t *testing.T) {
				directory := privateMapFixture(t)
				path := filepath.Join(directory, "conf", "sasl_passwd")
				target := filepath.Join(directory, "unchanged-target")
				if err := os.WriteFile(target, []byte("unchanged synthetic target"), 0644); err != nil {
					t.Fatal(err)
				}
				var err error
				switch kind {
				case "symlink":
					err = os.Symlink(target, path+suffix)
				case "directory":
					err = os.Mkdir(path+suffix, 0700)
				case "fifo":
					err = syscall.Mkfifo(path+suffix, 0600)
				}
				if err != nil {
					t.Fatal(err)
				}
				if err := writePrivateSMTPFile(path, "must not be written"); err == nil {
					t.Fatal("unsafe target accepted")
				}
				data, _ := os.ReadFile(target)
				info, _ := os.Stat(target)
				if string(data) != "unchanged synthetic target" || info.Mode().Perm() != 0644 {
					t.Fatal("symlink target was changed")
				}
				if suffix == ".db" {
					if _, err := os.Stat(path); !os.IsNotExist(err) {
						t.Fatal("plaintext written before unsafe database rejection")
					}
				}
			})
		}
	}
}

func TestPrivatePostmapRunnerPostconditionsAndFailureStopReload(t *testing.T) {
	for _, scenario := range []string{"success", "postmap-error", "missing-database", "symlink-after-postmap"} {
		t.Run(scenario, func(t *testing.T) {
			directory := privateMapFixture(t)
			for _, name := range []string{"sasl_passwd_primary", "sasl_passwd"} {
				if err := writePrivateSMTPFile(filepath.Join(directory, "conf", name), "synthetic credentials"); err != nil {
					t.Fatal(err)
				}
			}
			reloaded := false
			commands := [][]string{{"postmap", "/etc/postfix/conf/sasl_passwd_primary"}, {"postmap", "/etc/postfix/conf/sasl_passwd"}, {"postfix", "reload"}}
			err := runPrivatePostmapCommands(directory, commands, func(command []string) error {
				if command[0] == "postfix" {
					for _, name := range []string{"sasl_passwd_primary", "sasl_passwd"} {
						requirePrivateMap(t, filepath.Join(directory, "conf", name)+".db")
					}
					reloaded = true
					return nil
				}
				if scenario == "postmap-error" {
					return errors.New("synthetic postmap failure")
				}
				if scenario == "missing-database" {
					return nil
				}
				path := filepath.Join(directory, "conf", filepath.Base(command[1])) + ".db"
				if scenario == "symlink-after-postmap" {
					return os.Symlink(filepath.Join(directory, "conf", "sasl_passwd"), path)
				}
				return os.WriteFile(path, []byte("synthetic indexed credentials"), 0644)
			})
			if scenario == "success" {
				if err != nil || !reloaded {
					t.Fatal("safe postconditions did not allow final callback", err)
				}
			} else if err == nil || reloaded {
				t.Fatal("map failure must stop before reload")
			}
		})
	}
}

func TestPrivatePostmapUnsafeDatabaseStopsBeforeDecryption(t *testing.T) {
	directory := privateMapFixture(t)
	previous := postfixConfigDir
	postfixConfigDir = directory
	t.Cleanup(func() { postfixConfigDir = previous })
	if err := os.Symlink(filepath.Join(directory, "untouched"), filepath.Join(directory, "conf", "sasl_passwd_primary.db")); err != nil {
		t.Fatal(err)
	}
	err := generateRelayPwdFiles(context.Background(), []*entity.BmRelayConfig{{AuthUser: "synthetic-user", AuthMethod: "LOGIN", AuthPassword: "not valid encrypted hex"}})
	if err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Fatal("unsafe map must fail before credential decryption", err)
	}
}
