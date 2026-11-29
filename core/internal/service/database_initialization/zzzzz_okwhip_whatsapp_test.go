package database_initialization

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"os"
	"testing"
)

func TestW1MigrationDisabledAndDependencyGuards(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_W1_ENABLED", "false")
	if initializeWhatsApp(context.Background(), nil) != nil {
		t.Fatal("disabled migration accessed database")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_W1_ENABLED", "true")
	for _, missing := range []string{"BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Run(missing, func(t *testing.T) {
			for _, flag := range []string{"BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
				t.Setenv(flag, "true")
			}
			t.Setenv(missing, "false")
			if initializeWhatsApp(context.Background(), nil) == nil {
				t.Fatal("dependency bypass")
			}
		})
	}
}
func TestW1MigrationAtomicFailureStopsStartup(t *testing.T) {
	if os.Getenv("W1_TEST_POSTGRES") != "true" {
		t.Skip("isolated PG fixture lease required")
	}
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_W1_ENABLED", "BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(flag, "true")
	}
	db := bm4InitializationFixture(t)
	ctx := context.Background()
	for _, statement := range sourcing.SchemaStatements() {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `CREATE TABLE okwhip_whatsapp_identities(id INT PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	previous, previousError := registeredHandlers, initializationError
	t.Cleanup(func() { registeredHandlers = previous; initializationError = previousError })
	next := false
	registeredHandlers = []func(){func() { recordInitializationError("W1", initializeWhatsApp(ctx, db)) }, func() { next = true }}
	if runRegisteredHandlers() == nil || next {
		t.Fatal("failed migration did not stop startup")
	}
	row, err := db.GetOne(ctx, `SELECT to_regclass('okwhip_whatsapp_events') AS events`)
	if err != nil || row["events"].String() != "" {
		t.Fatal("migration partially committed")
	}
	if _, err = db.Exec(ctx, `DROP TABLE okwhip_whatsapp_identities`); err != nil {
		t.Fatal(err)
	}
	for repeat := 0; repeat < 2; repeat++ {
		if err = initializeWhatsApp(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
}
