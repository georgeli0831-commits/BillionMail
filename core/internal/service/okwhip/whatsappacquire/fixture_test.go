package whatsappacquire

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

func fixture(t *testing.T) (*Store, *sourcing.Store, sourcing.Strategy) {
	t.Helper()
	if os.Getenv("W2_TEST_POSTGRES") != "true" {
		t.Skip("set W2_TEST_POSTGRES=true under global PostgreSQL fixture lease")
	}
	enabledAcquire(t)
	ctx := context.Background()
	config := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(config)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("w2_acquire_%d", time.Now().UnixNano())
	exec(t, admin, `CREATE SCHEMA "`+schema+`"`)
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
	exec(t, db, `CREATE TABLE bm_contact_groups(id SERIAL PRIMARY KEY,name TEXT)`)
	exec(t, db, `INSERT INTO bm_contact_groups VALUES (1,'Synthetic')`)
	exec(t, db, `CREATE TABLE bm_contacts(id SERIAL PRIMARY KEY,email TEXT,group_id INT,active INT,status INT,create_time INT,UNIQUE(group_id,email))`)
	for repeat := 0; repeat < 2; repeat++ {
		for _, statement := range append(append(append(suppression.SchemaStatements(), sourcing.SchemaStatements()...), whatsapp.SchemaStatements()...), SchemaStatements()...) {
			exec(t, db, statement)
		}
	}
	data := sourcing.NewStore(db)
	configStrategy := sourcing.StrategyConfig{GroupID: 1, AllowedSources: []string{"manual", "customs"}, MaxCompanies: 1000, MaxQueries: 10, MaxPages: 10, MaxModelCalls: 10, MaxTokens: 10000, ReviewMode: "owner", Filters: filters()}
	strategy, err := data.CreateStrategy(ctx, "Synthetic foodservice", configStrategy, actor("strategy-seed"))
	if err != nil {
		t.Fatal(err)
	}
	return NewStore(db), data, strategy
}

func actor(key string) sourcing.Actor {
	return sourcing.Actor{ID: 1, Label: "ui:synthetic", Source: "ui", IdempotencyKey: key, Owner: true}
}

func candidate(t *testing.T, data *sourcing.Store, strategy sourcing.Strategy, name, country, role, key string) sourcing.CompanyDetail {
	t.Helper()
	input := sourcing.CompanyInput{Name: name, Domain: "synthetic.example.invalid", Country: country, State: "CA", EntityRole: role, CompanyType: "distributor_wholesale", Products: []string{"cream dispensers"}}
	detail, err := data.CreateCompany(context.Background(), strategy.ID, strategy.Version, input, actor(key))
	if err != nil {
		t.Fatal(err)
	}
	return detail
}

func exec(t *testing.T, db gdb.DB, query string, args ...any) {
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

func input(strategy sourcing.Strategy) StartInput {
	return StartInput{StrategyID: strategy.ID, StrategyVersion: strategy.Version, Filters: filters()}
}

func enabledAcquire(t *testing.T) {
	t.Helper()
	for _, flag := range []string{"W2", "W1", "U3", "U1", "BM4"} {
		t.Setenv("BILLIONMAIL_OKWHIP_"+flag+"_ENABLED", "true")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED", "false")
	t.Setenv("BILLIONMAIL_OKWHIP_U5_ENABLED", "false")
}
