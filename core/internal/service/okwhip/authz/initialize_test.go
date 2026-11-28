package authz_test

import (
	"billionmail-core/internal/service/okwhip/authz"
	"context"
	"errors"
	"golang.org/x/crypto/bcrypt"
	"testing"
)

func TestInitializeFreshAndRepeatedMigration(t *testing.T) {
	db := fixture(t, false)
	ctx := context.Background()
	calls := 0
	credentials := func() (string, string, error) { calls++; return "fixture-admin", "synthetic-local-password", nil }
	first, err := authz.Initialize(ctx, db, credentials)
	if err != nil || !first.Created || first.ID <= 0 {
		t.Fatalf("fresh: %+v %v", first, err)
	}
	account, err := db.GetOne(ctx, "SELECT * FROM account WHERE account_id=?", first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if bcrypt.CompareHashAndPassword([]byte(account["password"].String()), []byte("synthetic-local-password")) != nil {
		t.Fatal("fresh password hash mismatch")
	}
	execSQL(t, db, `INSERT INTO bm_options(name,value) VALUES ('API_TOKEN','synthetic-token-unchanged')`)
	second, err := authz.Initialize(ctx, db, func() (string, string, error) {
		t.Fatal("upgrade must not read replacement credentials")
		return "", "", errors.New("not used")
	})
	if err != nil || second.Created || second.ID != first.ID || calls != 1 {
		t.Fatalf("repeat: %+v %v calls%d", second, err, calls)
	}
	after, err := db.GetOne(ctx, "SELECT * FROM account WHERE account_id=?", first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Json() != account.Json() {
		t.Fatal("migration mutated existing administrator")
	}
	token, err := db.GetValue(ctx, `SELECT value FROM bm_options WHERE name='API_TOKEN'`)
	if err != nil || token.String() != "synthetic-token-unchanged" {
		t.Fatal("token changed", err)
	}
	if count(t, db, "account") != 1 || count(t, db, "role") != 2 || count(t, db, "permission") != 3 || count(t, db, "role_permission") != 3 || count(t, db, "account_role") != 1 {
		t.Fatal("migration not idempotent or assigned readonly")
	}
}

func TestInitializeUpgradePreservesMembershipAndRefusesPromotion(t *testing.T) {
	db := fixture(t, false)
	ctx := context.Background()
	execSQL(t, db, `INSERT INTO role(role_name,status) VALUES ('admin',1)`)
	execSQL(t, db, `INSERT INTO account(username,password,email,status) VALUES ('stable-admin','stable-hash','',1),('same-as-env','ordinary-hash','',1)`)
	execSQL(t, db, `INSERT INTO account_role(account_id,role_id) VALUES (1,1)`)
	execSQL(t, db, `INSERT INTO bm_options(name,value) VALUES ('API_TOKEN','retained-token')`)
	provider := func() (string, string, error) {
		t.Fatal("must not consult environment for existing accounts")
		return "same-as-env", "replacement", nil
	}
	result, err := authz.Initialize(ctx, db, provider)
	if err != nil || result.ID != 1 || result.Username != "stable-admin" {
		t.Fatalf("upgrade %+v %v", result, err)
	}
	ordinary, err := db.GetCount(ctx, `SELECT COUNT(*) FROM account_role WHERE account_id=2`)
	if err != nil || ordinary != 0 {
		t.Fatal("ordinary account promoted")
	}
	execSQL(t, db, `DELETE FROM account_role WHERE account_id=1`)
	if _, err = authz.Initialize(ctx, db, provider); err == nil {
		t.Fatal("missing admin binding must fail")
	}
	if count(t, db, "account_role") != 0 {
		t.Fatal("migration repaired missing binding by promotion")
	}
}

func TestInitializeTransactionFailureRollsBackFreshAccounts(t *testing.T) {
	db := fixture(t, false)
	ctx := context.Background()
	execSQL(t, db, `DROP TABLE role_permission`)
	if _, err := authz.Initialize(ctx, db, func() (string, string, error) { return "fixture-admin", "synthetic-local-password", nil }); err == nil {
		t.Fatal("migration failure swallowed")
	}
	if count(t, db, "account") != 0 || count(t, db, "account_role") != 0 || count(t, db, "role") != 0 || count(t, db, "permission") != 0 {
		t.Fatal("failed transaction retained new authorization rows")
	}
}
