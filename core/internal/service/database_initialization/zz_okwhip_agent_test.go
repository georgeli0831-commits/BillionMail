package database_initialization

import (
	"billionmail-core/internal/service/okwhip/authz"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestUMRegisteredAfterOriginalRBAC(t *testing.T) {
	rbacIndex, umIndex := -1, -1
	for index, handler := range registeredHandlers {
		file, _ := runtime.FuncForPC(reflect.ValueOf(handler).Pointer()).FileLine(reflect.ValueOf(handler).Pointer())
		switch filepath.Base(file) {
		case "rbac.go":
			rbacIndex = index
		case "zz_okwhip_agent.go":
			umIndex = index
		}
	}
	if rbacIndex < 0 || umIndex <= rbacIndex {
		t.Fatal("fresh schema role initialization must follow original RBAC", rbacIndex, umIndex)
	}
}

func TestUMInitializationOffAndInvalidFlagsDoNotUseDatabase(t *testing.T) {
	for _, off := range []string{"", "false", "TRUE"} {
		t.Setenv("BILLIONMAIL_OKWHIP_MCP_ENABLED", off)
		if err := initializeUM(context.Background(), nil); err != nil {
			t.Fatal("off used DB", err)
		}
	}
	t.Setenv("BILLIONMAIL_OKWHIP_MCP_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "false")
	if err := initializeUM(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "BM4") {
		t.Fatal("invalid flags reached DB", err)
	}
}

func TestUMInitializationRollbackStopsStartupAndDoesNotIssueAccounts(t *testing.T) {
	if os.Getenv("UM_TEST_POSTGRES") != "true" {
		t.Skip("set UM_TEST_POSTGRES=true with shared PG lease")
	}
	for _, key := range []string{"BILLIONMAIL_OKWHIP_MCP_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(key, "true")
	}
	db := bm4InitializationFixture(t)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE okwhip_agent_tokens(id INT PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	previous, previousError := registeredHandlers, initializationError
	t.Cleanup(func() { registeredHandlers = previous; initializationError = previousError })
	nextRan := false
	registeredHandlers = []func(){func() { recordInitializationError("UM", initializeUM(ctx, db)) }, func() { nextRan = true }}
	if err := runRegisteredHandlers(); err == nil || !strings.Contains(err.Error(), "UM initialization failed") || nextRan {
		t.Fatal("startup did not fail closed", err, nextRan)
	}
	row, err := db.GetOne(ctx, `SELECT to_regclass('okwhip_agent_calls') AS audit`)
	if err != nil || row["audit"].String() != "" {
		t.Fatal("migration partially committed", row, err)
	}
	if _, err := db.Exec(ctx, `DROP TABLE okwhip_agent_tokens`); err != nil {
		t.Fatal(err)
	}
	for repeat := 0; repeat < 2; repeat++ {
		if err := initializeUM(ctx, db); err != nil {
			t.Fatal("repair/idempotency", err)
		}
	}
	for _, table := range []string{"account", "account_role", "okwhip_agent_tokens", "okwhip_agent_owner_audit", "okwhip_agent_calls"} {
		count, err := db.GetCount(ctx, `SELECT COUNT(*) FROM `+table)
		if err != nil || count != 0 {
			t.Fatal("startup created identity/credential", table, count, err)
		}
	}
	count, err := db.GetCount(ctx, `SELECT COUNT(*) FROM role_permission`)
	if err != nil || count != len(authz.AgentActions()) {
		t.Fatal("least privilege permission metadata", count, err)
	}
}
