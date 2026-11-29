package whatsapp

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

func flags(t *testing.T) {
	t.Helper()
	for _, name := range []string{"W1", "U3", "U1", "BM4"} {
		t.Setenv("BILLIONMAIL_OKWHIP_"+name+"_ENABLED", "true")
	}
}

func fixture(t *testing.T) (*Store, *sourcing.Store, sourcing.CompanyDetail) {
	t.Helper()
	if os.Getenv("W1_TEST_POSTGRES") != "true" {
		t.Skip("set W1_TEST_POSTGRES=true under the global PostgreSQL fixture lease")
	}
	flags(t)
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("w1_whatsapp_%d", time.Now().UnixNano())
	execSQL(t, admin, `CREATE SCHEMA "`+schema+`"`)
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
	execSQL(t, db, `CREATE TABLE bm_contact_groups(id BIGINT PRIMARY KEY,name TEXT)`)
	execSQL(t, db, `INSERT INTO bm_contact_groups VALUES(1,'Synthetic')`)
	execSQL(t, db, `CREATE TABLE bm_contacts(id BIGSERIAL PRIMARY KEY,email TEXT,group_id BIGINT,active INT,status INT,create_time BIGINT,UNIQUE(group_id,email))`)
	for repeat := 0; repeat < 2; repeat++ {
		for _, statement := range append(append(suppression.SchemaStatements(), sourcing.SchemaStatements()...), SchemaStatements()...) {
			execSQL(t, db, statement)
		}
	}
	data := sourcing.NewStore(db)
	strategy, err := data.CreateStrategy(ctx, "Synthetic foodservice", sourcing.StrategyConfig{GroupID: 1, AllowedSources: []string{"manual"}, MaxCompanies: 100, MaxQueries: 10, MaxPages: 10, ReviewMode: "owner", Filters: sourcing.Filters{SchemaVersion: 1, Website: "any", PublicEmail: "any"}}, owner("strategy-create"))
	if err != nil {
		t.Fatal(err)
	}
	company, err := data.CreateCompany(ctx, strategy.ID, strategy.Version, sourcing.CompanyInput{Name: "Synthetic Bakery", Domain: "synthetic.example.invalid", EntityRole: "buyer", CompanyType: "bakery"}, owner("company-create"))
	if err != nil {
		t.Fatal(err)
	}
	return NewStore(db), data, company
}

func execSQL(t *testing.T, db gdb.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(context.Background(), query, args...); err != nil {
		t.Fatal(err)
	}
}
func count(t *testing.T, db gdb.DB, table string) int {
	t.Helper()
	n, err := db.GetCount(context.Background(), "SELECT COUNT(*) FROM "+table)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
func owner(key string) sourcing.Actor {
	return sourcing.Actor{ID: 1, Label: "ui:synthetic-owner", Source: "ui", Owner: true, IdempotencyKey: key}
}
func agent(key string) sourcing.Actor {
	return sourcing.Actor{ID: 2, Label: "mcp:synthetic-agent", Source: "mcp", Owner: false, IdempotencyKey: key, AfterTx: func(context.Context, gdb.TX, any) error { return nil }}
}
func input(companyID int64) IdentityInput {
	return IdentityInput{CompanyID: companyID, AccountRef: "synthetic-account", UserID: "synthetic-user", DisplayName: "Synthetic WhatsApp contact"}
}
func identity(t *testing.T, s *Store, companyID int64) Identity {
	t.Helper()
	r, err := s.CreateIdentity(context.Background(), input(companyID), owner("identity-create"))
	if err != nil {
		t.Fatal(err)
	}
	return r.Identity
}
