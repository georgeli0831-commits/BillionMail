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

func TestU2InitializationOffAndInvalidConfigNeverUsesDatabase(t *testing.T) {
	for _, value := range []string{"", "false", "TRUE"} {
		t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", value)
		if err := initializeU2(context.Background(), nil); err != nil {
			t.Fatal("off touched DB", err)
		}
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "false")
	if err := initializeU2(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "U1") {
		t.Fatal("invalid config reached DB", err)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_U2_PUBLIC_ORIGIN", "http://mail.example.invalid")
	if err := initializeU2(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatal("invalid origin reached DB", err)
	}
}

func TestU2InitializationFailureStopsStartupAndRollsBack(t *testing.T) {
	if os.Getenv("U2_TEST_POSTGRES") != "true" {
		t.Skip("set U2_TEST_POSTGRES=true with shared fixture lease")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_U2_PUBLIC_ORIGIN", "https://mail.example.invalid")
	ctx := context.Background()
	config := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(config)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("u2_init_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	config.Namespace = schema
	db, err := gdb.New(config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Close(ctx)
		if _, err := admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`); err != nil {
			t.Error(err)
		}
		_ = admin.Close(ctx)
	})
	if _, err := db.Exec(ctx, `CREATE TABLE okwhip_unsubscribe_tokens(id INT PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	previous := registeredHandlers
	defer func() { registeredHandlers = previous }()
	nextRan := false
	registeredHandlers = []func(){func() { recordInitializationError("U2", initializeU2(ctx, db)) }, func() { nextRan = true }}
	if err := runRegisteredHandlers(); err == nil || !strings.Contains(err.Error(), "U2") || nextRan {
		t.Fatal("U2 migration failure did not stop startup", err, nextRan)
	}
	row, err := db.GetOne(ctx, `SELECT to_regclass('okwhip_unsubscribe_audit') AS storage`)
	if err != nil || row["storage"].String() != "" {
		t.Fatal("failed migration partially committed", row, err)
	}
	if _, err := db.Exec(ctx, `DROP TABLE okwhip_unsubscribe_tokens`); err != nil {
		t.Fatal(err)
	}
	for repeat := 0; repeat < 2; repeat++ {
		if err := initializeU2(ctx, db); err != nil {
			t.Fatal("retry/idempotency failed", err)
		}
	}
}
