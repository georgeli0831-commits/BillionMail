package sourcing

import (
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

func fixture(t *testing.T) *Store {
	t.Helper()
	if os.Getenv("U3_TEST_POSTGRES") != "true" {
		t.Skip("set U3_TEST_POSTGRES=true under the global PostgreSQL fixture lease")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	ctx := context.Background()
	config := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(config)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("u3_sourcing_%d", time.Now().UnixNano())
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
	exec(t, db, `CREATE TABLE bm_contact_groups(id SERIAL PRIMARY KEY,name TEXT NOT NULL)`)
	exec(t, db, `INSERT INTO bm_contact_groups(id,name) VALUES (1,'Synthetic one'),(2,'Synthetic two')`)
	exec(t, db, `CREATE TABLE bm_contacts(id SERIAL PRIMARY KEY,email VARCHAR(320) NOT NULL,group_id INTEGER REFERENCES bm_contact_groups(id),active INTEGER DEFAULT 1,status INTEGER DEFAULT 0,create_time INTEGER NOT NULL DEFAULT 0,UNIQUE(group_id,email))`)
	for repeat := 0; repeat < 2; repeat++ {
		for _, statement := range append(suppression.SchemaStatements(), SchemaStatements()...) {
			exec(t, db, statement)
		}
	}
	return NewStore(db)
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

func createStrategy(t *testing.T, s *Store, key string) Strategy {
	t.Helper()
	strategy, err := s.CreateStrategy(context.Background(), "Synthetic foodservice", testConfig(), testActor(key))
	if err != nil {
		t.Fatal(err)
	}
	return strategy
}

func createCandidate(t *testing.T, s *Store, strategy Strategy, name, key string) CompanyDetail {
	t.Helper()
	detail, err := s.CreateCompany(context.Background(), strategy.ID, strategy.Version, testCompany(name), testActor(key))
	if err != nil {
		t.Fatal(err)
	}
	return detail
}

func contactCandidate(t *testing.T, s *Store, detail CompanyDetail, email, key string) CompanyDetail {
	t.Helper()
	detail, err := s.AddContact(context.Background(), detail.Company.ID, detail.Company.Version, testContact(email), testActor(key))
	if err != nil {
		t.Fatal(err)
	}
	return detail
}
