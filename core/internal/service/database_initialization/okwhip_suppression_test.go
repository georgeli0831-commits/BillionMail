package database_initialization

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

func TestU1InitializationOffAndWrongFlags(t *testing.T) {
	for _, value := range []string{"", "false", "TRUE"} {
		t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", value)
		if err := initializeU1(context.Background(), nil); err != nil {
			t.Fatalf("disabled initialization used database: %v", err)
		}
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "false")
	if err := initializeU1(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "BM4") {
		t.Fatalf("U1 without BM4 touched DB or did not stop: %v", err)
	}
}

func TestU1InitializationSQLFailureStopsStartupAndRollsBackSchema(t *testing.T) {
	if os.Getenv("U1_TEST_POSTGRES") != "true" {
		t.Skip("set U1_TEST_POSTGRES=true for isolated PostgreSQL initialization")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	ctx := context.Background()
	config := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(config)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("u1_init_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	config.Namespace = schema
	db, err := gdb.New(config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Close(ctx)
		_, err := admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`)
		if err != nil {
			t.Error(err)
		}
		_ = admin.Close(ctx)
	})
	if _, err = db.Exec(ctx, `CREATE TABLE okwhip_suppression_audit(id INT PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	previous := registeredHandlers
	defer func() { registeredHandlers = previous }()
	nextRan := false
	registeredHandlers = []func(){
		func() { recordInitializationError("U1", initializeU1(ctx, db)) },
		func() { nextRan = true },
	}
	if err = runRegisteredHandlers(); err == nil || !strings.Contains(err.Error(), "U1") || nextRan {
		t.Fatalf("migration SQL error did not stop startup: err=%v next=%t", err, nextRan)
	}
	row, err := db.GetOne(ctx, `SELECT to_regclass('okwhip_suppressions') AS relation`)
	if err != nil || row["relation"].String() != "" {
		t.Fatal("failed migration retained partial table", row, err)
	}
	if _, err = db.Exec(ctx, `DROP TABLE okwhip_suppression_audit`); err != nil {
		t.Fatal(err)
	}
	for repeat := 0; repeat < 2; repeat++ {
		if err = initializeU1(ctx, db); err != nil {
			t.Fatal("migration retry/idempotency failed", err)
		}
	}
}
