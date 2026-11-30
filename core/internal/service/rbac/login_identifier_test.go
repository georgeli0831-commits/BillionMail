package rbac

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"golang.org/x/crypto/bcrypt"
)

// Okwhip modification, 2026-11-30: isolated PostgreSQL schema; synthetic
// accounts only.
func accountFixture(t *testing.T) {
	t.Helper()
	if os.Getenv("BM1_TEST_POSTGRES") != "true" {
		t.Skip("set BM1_TEST_POSTGRES=true for the isolated local PostgreSQL fixture")
	}
	ctx := context.Background()
	config := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(config)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("login_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	config.Namespace = schema
	gdb.SetConfig(gdb.Config{gdb.DefaultGroupName: gdb.ConfigGroup{config}})
	t.Cleanup(func() { _, _ = admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`); _ = admin.Close(ctx) })
	hash, _ := bcrypt.GenerateFromPassword([]byte("synthetic-password"), bcrypt.MinCost)
	db, err := gdb.Instance()
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`CREATE TABLE account (account_id SERIAL PRIMARY KEY, username VARCHAR(64) NOT NULL UNIQUE, password VARCHAR(255) NOT NULL,
 email VARCHAR(255) NOT NULL, status SMALLINT NOT NULL, language VARCHAR(16) NOT NULL DEFAULT 'zh', last_login_time BIGINT NOT NULL DEFAULT 0,
 create_time BIGINT NOT NULL DEFAULT 0, update_time BIGINT NOT NULL DEFAULT 0)`,
	} {
		if _, err = db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range [][]any{
		{"owner", "Owner@Example.org", 1}, {"disabled", "disabled@example.org", 0},
		{"dup-a", "shared@example.org", 1}, {"dup-b", "SHARED@example.org", 1}, {"odd@example.org", "other@example.org", 1},
	} {
		if _, err = db.Exec(ctx, `INSERT INTO account(username,password,email,status) VALUES(?,?,?,?)`, row[0], string(hash), row[1], row[2]); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoginByUsernameOrUniqueEmail(t *testing.T) {
	accountFixture(t)
	ctx := context.Background()
	for identifier, want := range map[string]string{
		"owner": "owner", "owner@example.org": "owner", " OWNER@EXAMPLE.ORG ": "owner",
		// An exact username always wins over an email match (original behaviour).
		"odd@example.org": "odd@example.org",
	} {
		account, err := findLoginAccount(ctx, identifier)
		if err != nil || account.Username != want {
			t.Fatalf("%q -> %+v %v", identifier, account, err)
		}
	}
	for _, identifier := range []string{"shared@example.org", "nobody@example.org", "Owner", "", "%@example.org"} {
		if _, err := findLoginAccount(ctx, identifier); err == nil {
			t.Fatalf("%q resolved to an account", identifier)
		}
	}
	if _, err := Account().Login(ctx, "owner@example.org", "synthetic-password"); err != nil {
		t.Fatal("email password login failed", err)
	}
	if _, err := Account().Login(ctx, "owner@example.org", "wrong"); err == nil {
		t.Fatal("wrong password accepted")
	}
}

func TestVerifyAccountPasswordForIdentityChanges(t *testing.T) {
	accountFixture(t)
	ctx := context.Background()
	if err := VerifyAccountPassword(ctx, 1, "synthetic-password"); err != nil {
		t.Fatal("current password rejected", err)
	}
	for name, check := range map[string]func() error{
		"wrong password":   func() error { return VerifyAccountPassword(ctx, 1, "wrong") },
		"empty password":   func() error { return VerifyAccountPassword(ctx, 1, "") },
		"disabled account": func() error { return VerifyAccountPassword(ctx, 2, "synthetic-password") },
		"unknown account":  func() error { return VerifyAccountPassword(ctx, 999, "synthetic-password") },
		"no account":       func() error { return VerifyAccountPassword(ctx, 0, "synthetic-password") },
	} {
		if check() == nil {
			t.Fatal(name, "accepted")
		}
	}
}

func TestSetLoginEmailIsOwnAccountUniqueAndUnambiguous(t *testing.T) {
	accountFixture(t)
	ctx := context.Background()
	if email, err := SetLoginEmail(ctx, 1, "  New.Owner@Example.ORG "); err != nil || email != "new.owner@example.org" {
		t.Fatalf("own email not saved: %q %v", email, err)
	}
	if account, err := findLoginAccount(ctx, "NEW.owner@example.org"); err != nil || account.Username != "owner" {
		t.Fatal("new login email does not sign in", err)
	}
	if account, err := findLoginAccount(ctx, "owner"); err != nil || account.AccountId != 1 {
		t.Fatal("username login lost", err)
	}
	for name, value := range map[string]string{
		"another account's email (case-insensitive)": "OTHER@example.org",
		"another account's username":                 "odd@example.org",
		"invalid":                                    "not-an-email",
		"display-name form":                          "Owner <x@example.org>",
		"too long":                                   string(make([]byte, 300)) + "@example.org",
	} {
		if _, err := SetLoginEmail(ctx, 1, value); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	if _, err := SetLoginEmail(ctx, 2, "fresh@example.org"); err == nil {
		t.Fatal("disabled account changed its email")
	}
	// Two accounts racing for the same new address: exactly one wins.
	results := make(chan error, 2)
	for _, id := range []int64{3, 5} {
		go func(id int64) { _, err := SetLoginEmail(ctx, id, "race@example.org"); results <- err }(id)
	}
	wins := 0
	for i := 0; i < 2; i++ {
		if <-results == nil {
			wins++
		}
	}
	if wins != 1 {
		t.Fatalf("concurrent claims of one address: %d winners", wins)
	}
}
