package database_initialization

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/public"
	"billionmail-core/internal/service/rbac"
	"context"
	"fmt"
	"github.com/gogf/gf/v2/database/gdb"
	"os"
	"strings"
)

var bm4InitializationError error

var initializationError error

func recordInitializationError(feature string, err error) {
	if err != nil && initializationError == nil {
		initializationError = fmt.Errorf("%s initialization failed: %w", feature, err)
	}
}

func recordBM4InitializationError(err error) {
	if authz.Enabled() && err != nil && bm4InitializationError == nil {
		bm4InitializationError = err
	}
}

var bm4InitialCredentials authz.Credentials = func() (string, string, error) {
	name, err := public.DockerEnv("ADMIN_USERNAME")
	if err != nil {
		return "", "", err
	}
	// The production profile keeps the owner's administrator password out of
	// the env file, whose parser cannot carry every character a password may use.
	if path := os.Getenv(AdminPasswordFileEnv); path != "" {
		password, err := ReadAdminPasswordFile(path)
		return name, password, err
	}
	password, err := public.DockerEnv("ADMIN_PASSWORD")
	return name, password, err
}

// AdminPasswordFileEnv names an owner-placed file holding the password of the
// first administrator. It is read only when the account table is empty.
const AdminPasswordFileEnv = "BILLIONMAIL_OKWHIP_ADMIN_PASSWORD_FILE"

// ReadAdminPasswordFile returns the file's bytes verbatim except for one
// trailing line ending, so any length (up to bcrypt's 72 bytes) and any
// printable character the owner chose is preserved.
func ReadAdminPasswordFile(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("administrator password file unavailable")
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() == 0 || info.Size() > 4096 {
		return "", fmt.Errorf("administrator password file must be a private regular file")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("administrator password file unreadable")
	}
	value := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
	if value == "" || len(value) > 72 || strings.ContainsAny(value, "\x00\r\n") {
		return "", fmt.Errorf("administrator password must be 1-72 bytes on a single line")
	}
	return value, nil
}

var bm4InitialAPIToken = func(admin authz.InitialAdmin) (string, error) {
	token, _, err := rbac.JWT().GenerateApiToken(admin.ID, admin.Username, []string{"admin"})
	return token, err
}

// This replaces the legacy administrator mutation before it can run. Fresh
// credentials, bindings and token are committed together or all rolled back.
func initializeBM4RBAC(ctx context.Context, db gdb.DB) error {
	_, err := authz.Initialize(ctx, db, bm4InitialCredentials, func(ctx context.Context, tx gdb.TX, admin authz.InitialAdmin) error {
		option, err := tx.GetOne(`SELECT value FROM bm_options WHERE name='API_TOKEN'`)
		if err != nil {
			return err
		}
		previous := ""
		if !option.IsEmpty() {
			previous = option["value"].String()
			if previous != "" {
				return nil
			}
		}

		token, err := bm4InitialAPIToken(admin)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO bm_options(name,value) VALUES ('API_TOKEN',?) ON CONFLICT(name) DO UPDATE SET value=EXCLUDED.value WHERE bm_options.value=?`, token, previous)
		return err
	})
	return err
}

// The caller returns this error before API startup. Legacy handlers stay func().
func runRegisteredHandlers() error {
	bm4InitializationError = nil
	initializationError = nil
	for _, handler := range registeredHandlers {
		if handler != nil {
			handler()
		}
		if bm4InitializationError != nil {
			return fmt.Errorf("BM4 initialization failed: %w", bm4InitializationError)
		}
		if initializationError != nil {
			return initializationError
		}
	}
	registeredHandlers = registeredHandlers[:0]
	return nil
}
