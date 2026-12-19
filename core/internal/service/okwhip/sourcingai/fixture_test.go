package sourcingai

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingweb"
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
)

type aiFixture struct {
	db         gdb.DB
	store      *Store
	strategy   sourcing.Strategy
	company    sourcing.CompanyDetail
	p          authz.Principal
	active     atomic.Bool
	modelCalls atomic.Int64
	fetchCalls atomic.Int64
}

func newAIFixture(t *testing.T) *aiFixture {
	t.Helper()
	if os.Getenv("U5_TEST_POSTGRES") != "true" {
		t.Skip("U5 isolated PG opt-in; use global fixture lease and -p 1")
	}
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_U5_ENABLED", "BILLIONMAIL_OKWHIP_U5_RESEARCH_ENABLED", "BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(flag, "true")
	}
	ctx := context.Background()
	port := os.Getenv("BILLIONMAIL_TEST_POSTGRES_PORT")
	if port == "" {
		port = "25439"
	}
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: port, User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("u5_ai_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal("fixture schema unavailable")
	}
	node.Namespace = schema
	db, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Close(ctx)
		_, _ = admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`)
		_ = admin.Close(ctx)
	})
	f := &aiFixture{db: db, p: authz.Principal{Channel: "ui", AccountID: 1}}
	f.active.Store(true)
	for _, statement := range append(append(suppression.SchemaStatements(), sourcing.SchemaStatements()...), SchemaStatements()...) {
		f.exec(t, statement)
	}
	f.exec(t, `CREATE TABLE bm_contact_groups(id BIGINT PRIMARY KEY,name TEXT)`)
	f.exec(t, `INSERT INTO bm_contact_groups VALUES(1,'Synthetic group')`)
	f.exec(t, `CREATE TABLE bm_contacts(id BIGSERIAL PRIMARY KEY,email TEXT,group_id BIGINT,active INT,status INT,create_time BIGINT,UNIQUE(group_id,email))`)
	config := sourcing.StrategyConfig{GroupID: 1, Products: []string{"whipped cream"}, AllowedSources: []string{"web", "manual"}, RequiredFields: []string{"company_type", "products", "email"}, MaxCompanies: 50, MaxQueries: 10, MaxPages: 10, MaxModelCalls: 10, MaxTokens: 100000, ReviewMode: "owner", Filters: sourcing.Filters{SchemaVersion: 1, Website: "any", PublicEmail: "any"}}
	f.strategy, err = sourcing.NewStore(db).CreateStrategy(ctx, "Synthetic AI strategy", config, f.actor("strategy-create"))
	if err != nil {
		t.Fatal(err)
	}
	f.company, err = sourcing.NewStore(db).CreateCompany(ctx, f.strategy.ID, 1, sourcing.CompanyInput{Name: "Synthetic Bakery", Domain: "example.com", EntityRole: "buyer", CompanyType: "unknown"}, f.actor("company-create"))
	if err != nil {
		t.Fatal(err)
	}
	f.store = NewStore(db)
	f.store.authorize = func(context.Context, authz.Principal, authz.Action) error {
		if !f.active.Load() {
			return authz.ErrActionDenied
		}
		return nil
	}
	f.store.loadModel = func(string, string) (modelConfig, error) {
		return modelConfig{Supplier: "synthetic", Model: "synthetic-model", MaxOutput: 1024}, nil
	}
	f.store.fetch = func(ctx context.Context, url string, before func(context.Context) error) (sourcingweb.Page, error) {
		f.fetchCalls.Add(1)
		for attempt := 0; attempt < 2; attempt++ {
			if err := before(ctx); err != nil {
				return sourcingweb.Page{}, err
			}
		}
		return sourcingweb.Page{SourceURL: url, RetrievedAt: time.Now().Unix(), ContentHash: "synthetic-page-hash", Text: "We operate a bakery and use whipped cream. Email sales@example.com."}, nil
	}
	f.store.modelCall = func(ctx context.Context, model modelConfig, request modelRequest) (modelResponse, error) {
		f.modelCalls.Add(1)
		return modelResponse{Input: 100, Output: 100, Total: 200, Content: outputJSON(
			modelFinding{Field: "company_type", Value: "bakery", Label: "inference", Quote: "We operate a bakery and use whipped cream.", SourceURL: "https://example.com/"},
			modelFinding{Field: "products", Value: "whipped cream", Label: "fact", Quote: "We operate a bakery and use whipped cream.", SourceURL: "https://example.com/"},
			modelFinding{Field: "email", Value: "sales@example.com", Label: "fact", Quote: "Email sales@example.com.", SourceURL: "https://example.com/"})}, nil
	}
	return f
}
func (f *aiFixture) actor(key string) sourcing.Actor {
	return sourcing.Actor{ID: 1, Label: "synthetic-owner", Source: "ui", Owner: true, IdempotencyKey: key}
}
func (f *aiFixture) input(mode string) StartInput {
	input := StartInput{StrategyID: f.strategy.ID, StrategyVersion: 1, CompanyIDs: []int64{f.company.Company.ID}, Filters: f.strategy.Config.Filters, Mode: mode, URLs: []CompanyURLs{}}
	if mode == "research" {
		input.SupplierName = "synthetic"
		input.ModelID = "synthetic-model"
	}
	return input
}
func (f *aiFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.db.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal("fixture SQL failed")
	}
}
func (f *aiFixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	n, err := f.db.GetCount(context.Background(), sql, args...)
	if err != nil {
		t.Fatal("fixture count failed")
	}
	return n
}
func (f *aiFixture) startRuntime(t *testing.T) *Runtime {
	t.Helper()
	runtime, err := StartRuntime(context.Background(), f.store)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if runtime.Stop(ctx) != nil {
			t.Error("runtime did not stop")
		}
	})
	return runtime
}
func (f *aiFixture) wait(t *testing.T, id string, statuses ...string) Run {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		row, err := f.db.GetOne(context.Background(), `SELECT * FROM okwhip_sourcing_ai_runs WHERE id=?`, id)
		if err == nil {
			run, err := runFromRow(row)
			if err == nil && includes(statuses, run.Status) {
				return run
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("job did not reach expected safe state")
	return Run{}
}
