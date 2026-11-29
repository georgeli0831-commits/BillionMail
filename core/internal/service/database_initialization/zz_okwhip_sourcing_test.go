package database_initialization

import (
	"context"
	"os"
	"testing"
)

func TestU3InitializationOffAndInvalidFlags(t *testing.T) {
	for _, off := range []string{"", "false", "TRUE"} {
		t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", off)
		if initializeU3(context.Background(), nil) != nil {
			t.Fatal("disabled U3 used database")
		}
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "false")
	if initializeU3(context.Background(), nil) == nil {
		t.Fatal("missing U1 accepted")
	}
}

func TestU3InitializationRollbackStopsStartup(t *testing.T) {
	if os.Getenv("U3_TEST_POSTGRES") != "true" {
		t.Skip("isolated PG fixture lease required")
	}
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(flag, "true")
	}
	db := bm4InitializationFixture(t)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE okwhip_sourcing_companies(id INT PRIMARY KEY)`); err != nil {
		t.Fatal("synthetic DDL failed")
	}
	previous, previousError := registeredHandlers, initializationError
	t.Cleanup(func() { registeredHandlers = previous; initializationError = previousError })
	next := false
	registeredHandlers = []func(){func() { recordInitializationError("U3", initializeU3(ctx, db)) }, func() { next = true }}
	if runRegisteredHandlers() == nil || next {
		t.Fatal("failed U3 migration did not stop startup")
	}
	row, err := db.GetOne(ctx, `SELECT to_regclass('okwhip_sourcing_strategies') AS strategies`)
	if err != nil || row["strategies"].String() != "" {
		t.Fatal("migration partially committed")
	}
	if _, err := db.Exec(ctx, `DROP TABLE okwhip_sourcing_companies`); err != nil {
		t.Fatal("synthetic repair failed")
	}
	for repeat := 0; repeat < 2; repeat++ {
		if initializeU3(ctx, db) != nil {
			t.Fatal("U3 schema repair/idempotency failed")
		}
	}
	n, err := db.GetCount(ctx, `SELECT COUNT(*) FROM okwhip_sourcing_companies`)
	if err != nil || n != 0 {
		t.Fatal("migration created business data")
	}
}
