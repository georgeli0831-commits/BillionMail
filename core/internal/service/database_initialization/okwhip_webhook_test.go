package database_initialization

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

func TestBM2InitializationOffDoesNoDatabaseWork(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_BM2_ENABLED", "false")
	if err := initializeBM2(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
}

func TestBM2InitializationErrorsPropagateWithBM4Off(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "false")
	previous := registeredHandlers
	defer func() { registeredHandlers = previous }()
	sentinel, nextRan := errors.New("synthetic schema failure"), false
	registeredHandlers = []func(){
		func() { recordInitializationError("BM2", sentinel) },
		func() { nextRan = true },
	}
	if err := runRegisteredHandlers(); !errors.Is(err, sentinel) || !strings.Contains(err.Error(), "BM2") || nextRan {
		t.Fatalf("schema error did not stop startup: err=%v next=%v", err, nextRan)
	}
	registeredHandlers = []func(){func() { nextRan = true }}
	if err := runRegisteredHandlers(); err != nil || !nextRan {
		t.Fatalf("stale startup error survived retry: %v", err)
	}
}

func TestBM2InitializationPostgresFailure(t *testing.T) {
	if os.Getenv("BM2_TEST_POSTGRES") != "true" {
		t.Skip("set BM2_TEST_POSTGRES=true for isolated PostgreSQL initialization test")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_BM2_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "false")
	ctx := context.Background()
	config := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(config)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("bm2_init_%d", time.Now().UnixNano())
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
		_, _ = admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`)
		_ = admin.Close(ctx)
	})
	if _, err = db.Exec(ctx, `CREATE TABLE okwhip_webhook_source(id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	previous := registeredHandlers
	defer func() { registeredHandlers = previous }()
	nextRan := false
	registeredHandlers = []func(){
		func() { recordInitializationError("BM2", initializeBM2(ctx, db)) },
		func() { nextRan = true },
	}
	if err = runRegisteredHandlers(); err == nil || !strings.Contains(err.Error(), "BM2") || nextRan {
		t.Fatalf("actual migration error did not stop startup: err=%v next=%v", err, nextRan)
	}
}
