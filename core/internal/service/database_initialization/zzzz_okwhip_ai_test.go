package database_initialization

import (
	"context"
	"os"
	"testing"
)

func TestAIInitializationOffAndDependencyFlags(t *testing.T) {
	for _, off := range []string{"", "false", "TRUE"} {
		t.Setenv("BILLIONMAIL_OKWHIP_U5_ENABLED", off)
		if initializeSourcingAI(context.Background(), nil) != nil {
			t.Fatal("disabled AI accessed database")
		}
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U5_ENABLED", "true")
	for _, dependency := range []string{"BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Run(dependency, func(t *testing.T) {
			for _, flag := range []string{"BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
				t.Setenv(flag, "true")
			}
			t.Setenv(dependency, "false")
			if initializeSourcingAI(context.Background(), nil) == nil {
				t.Fatal("AI accepted missing startup dependency")
			}
		})
	}
}

func TestAIInitializationRollbackStopsStartup(t *testing.T) {
	if os.Getenv("U5_TEST_POSTGRES") != "true" {
		t.Skip("isolated PG fixture lease required")
	}
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_U5_ENABLED", "BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(flag, "true")
	}
	db := bm4InitializationFixture(t)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE okwhip_sourcing_ai_runs(id INT PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	previous, previousError := registeredHandlers, initializationError
	t.Cleanup(func() { registeredHandlers = previous; initializationError = previousError })
	next := false
	registeredHandlers = []func(){func() { recordInitializationError("U5", initializeSourcingAI(ctx, db)) }, func() { next = true }}
	if runRegisteredHandlers() == nil || next {
		t.Fatal("failed AI migration did not stop startup")
	}
	row, err := db.GetOne(ctx, `SELECT to_regclass('okwhip_sourcing_ai_results') AS results`)
	if err != nil || row["results"].String() != "" {
		t.Fatal("AI migration partially committed")
	}
	if _, err := db.Exec(ctx, `DROP TABLE okwhip_sourcing_ai_runs`); err != nil {
		t.Fatal(err)
	}
	for repeat := 0; repeat < 2; repeat++ {
		if err := initializeSourcingAI(ctx, db); err != nil {
			t.Fatal("AI schema repair/idempotency failed", err)
		}
	}
}
