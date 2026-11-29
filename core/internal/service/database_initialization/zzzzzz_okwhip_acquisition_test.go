package database_initialization

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"context"
	"os"
	"testing"
)

func TestW2MigrationOffAndAllDependencies(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_W2_ENABLED", "false")
	if initializeAcquisition(context.Background(), nil) != nil {
		t.Fatal("off migration accessed database")
	}
	flags := []string{"BILLIONMAIL_OKWHIP_W1_ENABLED", "BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"}
	t.Setenv("BILLIONMAIL_OKWHIP_W2_ENABLED", "true")
	for _, missing := range flags {
		t.Run(missing, func(t *testing.T) {
			for _, flag := range flags {
				t.Setenv(flag, "true")
			}
			t.Setenv(missing, "false")
			if initializeAcquisition(context.Background(), nil) == nil {
				t.Fatal("missing dependency bypass")
			}
		})
	}
}
func TestW2MigrationRollbackAndStartupStop(t *testing.T) {
	if os.Getenv("W2_TEST_POSTGRES") != "true" {
		t.Skip("isolated PG fixture lease required")
	}
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_W2_ENABLED", "BILLIONMAIL_OKWHIP_W1_ENABLED", "BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(flag, "true")
	}
	db := bm4InitializationFixture(t)
	ctx := context.Background()
	for _, sql := range append(sourcing.SchemaStatements(), whatsapp.SchemaStatements()...) {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `CREATE TABLE okwhip_whatsapp_acquire_runs(id INT PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	prior, priorErr := registeredHandlers, initializationError
	t.Cleanup(func() { registeredHandlers = prior; initializationError = priorErr })
	next := false
	registeredHandlers = []func(){func() { recordInitializationError("W2", initializeAcquisition(ctx, db)) }, func() { next = true }}
	if runRegisteredHandlers() == nil || next {
		t.Fatal("failed migration continued startup")
	}
	row, err := db.GetOne(ctx, `SELECT to_regclass('okwhip_whatsapp_acquisition_transfers') AS transfer,to_regclass('okwhip_whatsapp_acquire_audit') AS audit`)
	if err != nil || row["transfer"].String() != "" || row["audit"].String() != "" {
		t.Fatal("partial migration committed")
	}
	if _, err = db.Exec(ctx, `DROP TABLE okwhip_whatsapp_acquire_runs`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = initializeAcquisition(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
}
