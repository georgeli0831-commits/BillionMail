package database_initialization

import (
	"context"
	"os"
	"testing"
)

func TestSearchInitializationOffAndDependencyFlags(t *testing.T) {
	for _, off := range []string{"", "false", "TRUE"} {
		t.Setenv("BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED", off)
		if initializeSourcingSearch(context.Background(), nil) != nil {
			t.Fatal("disabled search accessed database")
		}
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED", "true")
	for _, dependency := range []string{"BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Run(dependency, func(t *testing.T) {
			for _, flag := range []string{"BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
				t.Setenv(flag, "true")
			}
			t.Setenv(dependency, "false")
			if initializeSourcingSearch(context.Background(), nil) == nil {
				t.Fatal("missing dependency accepted")
			}
		})
	}
}

func TestSearchInitializationRollbackStopsStartup(t *testing.T) {
	if os.Getenv("U3_SEARCH_TEST_POSTGRES") != "true" {
		t.Skip("isolated PG fixture lease required")
	}
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED", "BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(flag, "true")
	}
	db := bm4InitializationFixture(t)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE okwhip_sourcing_search_runs(id INT PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	previous, previousError := registeredHandlers, initializationError
	t.Cleanup(func() { registeredHandlers = previous; initializationError = previousError })
	next := false
	registeredHandlers = []func(){func() { recordInitializationError("U3b", initializeSourcingSearch(ctx, db)) }, func() { next = true }}
	if runRegisteredHandlers() == nil || next {
		t.Fatal("failed search migration did not stop startup")
	}
	row, err := db.GetOne(ctx, `SELECT to_regclass('okwhip_sourcing_search_hits') AS hits`)
	if err != nil || row["hits"].String() != "" {
		t.Fatal("search migration partially committed")
	}
	if _, err := db.Exec(ctx, `DROP TABLE okwhip_sourcing_search_runs`); err != nil {
		t.Fatal(err)
	}
	for repeat := 0; repeat < 2; repeat++ {
		if err := initializeSourcingSearch(ctx, db); err != nil {
			t.Fatal("search schema repair/idempotency failed", err)
		}
	}
}
