package database_initialization

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/public"
)

func TestBM4FreshAdminTokenInitialization(t *testing.T) {
	if os.Getenv("BM4_TEST_POSTGRES") != "true" {
		t.Skip("set BM4_TEST_POSTGRES=true for isolated PostgreSQL initialization")
	}
	for _, option := range []string{"absent", "empty"} {
		t.Run(option, func(t *testing.T) {
			t.Setenv("BM4_FRESH_TOKEN_FIXTURE", option)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestBM4FreshAdminTokenFixture$", "-test.v", "-test.timeout=25s")
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("fresh token PostgreSQL subprocess: %v\n%s", err, output)
			} else {
				t.Logf("%s", output)
			}
		})
	}
}

func TestBM4FreshAdminTokenFixture(t *testing.T) {
	option := os.Getenv("BM4_FRESH_TOKEN_FIXTURE")
	if option == "" {
		t.Skip("subprocess-only fresh administrator token fixture")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	db := bm4InitializationFixture(t)
	ctx := context.Background()
	execute := func(query string) {
		t.Helper()
		if _, err := db.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	if option == "empty" {
		execute(`INSERT INTO bm_options(name,value) VALUES ('API_TOKEN','')`)
	}
	credentials, createToken := bm4InitialCredentials, bm4InitialAPIToken
	t.Cleanup(func() { bm4InitialCredentials, bm4InitialAPIToken = credentials, createToken })
	credentialCalls, tokenCalls := 0, 0
	bm4InitialCredentials = func() (string, string, error) {
		credentialCalls++
		return "synthetic-fresh-admin", "synthetic-fresh-password", nil
	}
	tokenFailure := errors.New("synthetic token generation failure")
	bm4InitialAPIToken = func(authz.InitialAdmin) (string, error) {
		tokenCalls++
		return "", tokenFailure
	}
	assertRollback := func() {
		t.Helper()
		for _, table := range []string{"account", "role", "permission", "account_role", "role_permission"} {
			count, err := db.GetCount(ctx, "SELECT COUNT(*) FROM "+table)
			if err != nil || count != 0 {
				t.Fatalf("failed fresh initialization committed %s: rows=%d err=%v", table, count, err)
			}
		}
		wantOptions := 0
		if option == "empty" {
			wantOptions = 1
		}
		count, err := db.GetCount(ctx, "SELECT COUNT(*) FROM bm_options")
		if err != nil || count != wantOptions {
			t.Fatalf("failed initialization changed original options: rows=%d err=%v", count, err)
		}
	}
	if err := initializeBM4RBAC(ctx, db); !errors.Is(err, tokenFailure) {
		t.Fatalf("token generation failure did not propagate: %v", err)
	}
	assertRollback()
	var expectedToken string
	bm4InitialAPIToken = func(admin authz.InitialAdmin) (string, error) {
		tokenCalls++
		if !admin.Created || admin.ID < 1 || admin.Username != "synthetic-fresh-admin" {
			t.Fatal("token creator did not receive this fresh administrator")
		}
		expectedToken = fmt.Sprintf("synthetic-api-token-for-%d", admin.ID)
		return expectedToken, nil
	}
	execute(`CREATE FUNCTION reject_fixture_token() RETURNS TRIGGER AS $$ BEGIN RAISE EXCEPTION 'synthetic token persistence failure'; END $$ LANGUAGE plpgsql`)
	execute(`CREATE TRIGGER reject_fixture_token BEFORE INSERT OR UPDATE ON bm_options FOR EACH ROW EXECUTE FUNCTION reject_fixture_token()`)
	if err := initializeBM4RBAC(ctx, db); err == nil || !strings.Contains(err.Error(), "synthetic token persistence failure") {
		t.Fatalf("token persistence failure did not propagate distinctly: %v", err)
	}
	assertRollback()
	execute(`DROP TRIGGER reject_fixture_token ON bm_options`)
	execute(`DROP FUNCTION reject_fixture_token()`)
	if err := initializeBM4RBAC(ctx, db); err != nil {
		t.Fatalf("fresh initialization retry failed: %v", err)
	}
	if credentialCalls != 3 || tokenCalls != 3 {
		t.Fatalf("fresh retries did not use synthetic providers exactly once each: credentials=%d tokens=%d", credentialCalls, tokenCalls)
	}
	var stored string
	if err := public.NewOptionsMgr().GetOption(ctx, "API_TOKEN", &stored); err != nil || stored != expectedToken {
		t.Fatalf("real OptionsMgr did not read back the exact creator token: equal=%t err=%v", stored == expectedToken, err)
	}
	before, err := db.GetOne(ctx, `SELECT account_id,username,password FROM account WHERE username='synthetic-fresh-admin'`)
	if err != nil || before.IsEmpty() {
		t.Fatalf("retry administrator missing: %v", err)
	}
	if err := initializeBM4RBAC(ctx, db); err != nil {
		t.Fatalf("subsequent existing-admin initialization failed: %v", err)
	}
	if credentialCalls != 3 || tokenCalls != 3 {
		t.Fatal("existing administrator caused credentials or token to be regenerated")
	}
	after, err := db.GetOne(ctx, `SELECT account_id,username,password FROM account WHERE account_id=?`, before["account_id"].Int64())
	if err != nil || after.IsEmpty() || after["username"].String() != before["username"].String() || after["password"].String() != before["password"].String() {
		t.Fatal("existing administrator identity or password changed after retry")
	}
	if err := public.NewOptionsMgr().GetOption(ctx, "API_TOKEN", &stored); err != nil || stored != expectedToken {
		t.Fatal("existing token bytes changed after retry")
	}
}
