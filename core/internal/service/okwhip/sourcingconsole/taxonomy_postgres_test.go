package sourcingconsole

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"errors"
	"fmt"
	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"os"
	"testing"
	"time"
)

func TestTaxonomyUIPrincipalUsesFreshRolesAndExactBody(t *testing.T) {
	if os.Getenv("U3_TEST_POSTGRES") != "true" {
		t.Skip("requires isolated local PostgreSQL fixture")
	}
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(flag, "true")
	}
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("taxonomy_console_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	node.Namespace = schema
	db, err := gdb.New(node)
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
	statements := []string{
		`CREATE TABLE account(account_id BIGINT PRIMARY KEY,status INTEGER NOT NULL)`,
		`CREATE TABLE role(role_id BIGINT PRIMARY KEY,role_name TEXT NOT NULL,status INTEGER NOT NULL)`,
		`CREATE TABLE account_role(account_id BIGINT,role_id BIGINT)`,
		`INSERT INTO account VALUES (1,1),(2,1)`,
		`INSERT INTO role VALUES (1,'admin',1),(2,'readonly',1)`,
		`INSERT INTO account_role VALUES (1,1),(2,2)`,
	}
	statements = append(statements, suppression.SchemaStatements()...)
	statements = append(statements, sourcing.SchemaStatements()...)
	for _, sql := range statements {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	principal := authz.Principal{Channel: "ui", AccountID: 1}
	raw := []byte(`{"kind":"industry","label":"Culinary equipment","idempotency_key":"taxonomy-console-save"}`)
	result, mutation, err := Execute(ctx, db, principal, authz.SourcingLabelsSave, raw, nil)
	if err != nil || !mutation || result.(sourcing.TaxonomyLabel).ID <= 0 {
		t.Fatal("admin save", err)
	}
	for _, body := range []string{
		`{"kind":"industry","label":"Wrong","idempotency_key":"taxonomy-invalid-actor","actor":"admin"}`,
		`{"kind":"industry","label":"Wrong","label":"Changed","idempotency_key":"taxonomy-duplicate-key"}`,
		`{"kind":"industry","label":null,"idempotency_key":"taxonomy-null"}`,
	} {
		if _, _, err := Execute(ctx, db, principal, authz.SourcingLabelsSave, []byte(body), nil); err == nil {
			t.Fatal("untrusted body allowed")
		}
	}
	list := []byte(`{"kind":"industry","query":"culinary","limit":50,"offset":0}`)
	page, _, err := Execute(ctx, db, principal, authz.SourcingLabelsList, list, nil)
	if err != nil || page.(sourcing.TaxonomyPage).Total != 1 {
		t.Fatal("persisted UI list", err)
	}
	if _, _, err := Execute(ctx, db, authz.Principal{Channel: "ui", AccountID: 2}, authz.SourcingLabelsList, list, nil); !errors.Is(err, authz.ErrActionDenied) {
		t.Fatal("readonly role obtained admin data", err)
	}
	if _, err := db.Exec(ctx, `UPDATE role SET status=0 WHERE role_id=1`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Execute(ctx, db, principal, authz.SourcingLabelsList, list, nil); !errors.Is(err, authz.ErrActionDenied) {
		t.Fatal("stale admin role reused", err)
	}
}
