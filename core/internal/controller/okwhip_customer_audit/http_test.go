package okwhip_customer_audit

// Real GF HTTP server, real request validation and binding, and an isolated
// local PostgreSQL schema. Synthetic data only.

import (
	"billionmail-core/internal/service/middlewares"
	"billionmail-core/internal/service/okwhip/customeraudit"
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

func httpFixture(t *testing.T) (gdb.DB, func(path, body string) (bool, json.RawMessage)) {
	t.Helper()
	if os.Getenv("BM1_TEST_POSTGRES") != "true" {
		t.Skip("set BM1_TEST_POSTGRES=true for the isolated local PostgreSQL fixture")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_PUBLIC_URL", "https://console.example")
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("customer_audit_http_%d", time.Now().UnixNano())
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
		_, _ = admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`)
		_ = admin.Close(ctx)
	})
	statements := []string{
		`CREATE TABLE account (account_id BIGINT PRIMARY KEY, status INTEGER NOT NULL)`,
		`CREATE TABLE role (role_id BIGINT PRIMARY KEY, role_name TEXT NOT NULL, status INTEGER NOT NULL)`,
		`CREATE TABLE account_role (account_id BIGINT NOT NULL, role_id BIGINT NOT NULL)`,
		`INSERT INTO account VALUES (1,1)`, `INSERT INTO role VALUES (1,'admin',1)`, `INSERT INTO account_role VALUES (1,1)`,
	}
	statements = append(statements, sourcing.SchemaStatements()...)
	statements = append(statements, customeraudit.SchemaStatements()...)
	statements = append(statements, `INSERT INTO okwhip_sourcing_strategies(id,name,config,created_at,updated_at) VALUES(1,'s','{}',1,1)`,
		`INSERT INTO okwhip_sourcing_companies(strategy_id,strategy_version,name,normalized_name,domain,country,state,entity_role,data,created_at,updated_at)
 VALUES(1,1,'Acme','acme','acme.example','US','CA','buyer','{}',1,1),(1,1,'Acme','acme','acme.example','US','CA','buyer','{}',1,1)`)
	for _, statement := range statements {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(statement, err)
		}
	}
	oldStore, oldAdmin := store, liveAdmin
	store = func() *customeraudit.Store { return customeraudit.NewStore(db) }
	t.Cleanup(func() { store, liveAdmin = oldStore, oldAdmin })

	server := g.Server(fmt.Sprintf("customer-audit-http-%d", time.Now().UnixNano()))
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	server.SetLogStdout(false)
	server.Group("/api", func(group *ghttp.RouterGroup) {
		group.Middleware(func(r *ghttp.Request) {
			r.SetCtxVar("accountId", int64(1)) // the console login middleware's role
			r.Middleware.Next()
		}, middlewares.HandleApiResponse)
		group.Bind(NewV1())
	})
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown() })
	client := http.Client{Timeout: 5 * time.Second}
	post := func(path, body string) (bool, json.RawMessage) {
		t.Helper()
		request, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/api%s", server.GetListenedPort(), path), strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("X-Okwhip-Login", "1")
		request.Header.Set("Sec-Fetch-Site", "same-origin")
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		raw, _ := io.ReadAll(response.Body)
		var out struct {
			Success bool            `json:"success"`
			Data    json.RawMessage `json:"data"`
			Msg     string          `json:"msg"`
		}
		if json.Unmarshal(raw, &out) != nil {
			t.Fatalf("not JSON: %s", raw)
		}
		return out.Success, raw
	}
	return db, post
}

// ① A valid browser body with one kind must reach the controller and commit
// a run; GF validation must not reject the slice.
func TestCreateRunOverHTTPAcceptsKindLists(t *testing.T) {
	db, post := httpFixture(t)
	liveAdmin = func(context.Context, int64) bool { return true }
	ok, raw := post("/okwhip/customer-audit/runs/create", `{"kinds":["company"],"idempotency_key":"http-run-key-000001"}`)
	if !ok {
		t.Fatalf("one-kind create was rejected: %s", raw)
	}
	if n, _ := db.GetValue(context.Background(), `SELECT total FROM okwhip_customer_audit_runs`); n.Int() != 2 {
		t.Fatalf("run not committed with the real total: %s", raw)
	}
	// Steps, decisions and the larger lists also pass binding.
	if ok, raw := post("/okwhip/customer-audit/runs/step", `{"run_id":1}`); !ok {
		t.Fatalf("step: %s", raw)
	}
	if ok, raw := post("/okwhip/customer-audit/findings/decide", `{"finding_id":999,"finding_version":1,"decision":"archive","canonical_id":1,"archive_ids":[2,3,4,5,6,7,8,9,10,11,12],"idempotency_key":"http-decide-key-0001"}`); ok || !strings.Contains(string(raw), "审查记录不存在") {
		t.Fatalf("decide must reach the service and answer not found: %s", raw)
	}
	// Invalid input is still refused, by the service.
	for _, body := range []string{`{"kinds":[],"idempotency_key":"http-run-key-000002"}`, `{"kinds":["company","company"],"idempotency_key":"http-run-key-000003"}`, `{"kinds":["nope"],"idempotency_key":"http-run-key-000004"}`} {
		if ok, raw := post("/okwhip/customer-audit/runs/create", body); ok {
			t.Fatalf("invalid kinds accepted: %s -> %s", body, raw)
		}
	}
}

// ② The guard passes, then the account is deactivated before the Store
// transaction: the HTTP call fails and nothing is committed.
func TestCreateRunOverHTTPRechecksAdminBeforeCommit(t *testing.T) {
	db, post := httpFixture(t)
	liveAdmin = func(ctx context.Context, accountID int64) bool {
		// Guard succeeds, then the admin is revoked before the Store runs.
		_, _ = db.Exec(ctx, `UPDATE account SET status=0 WHERE account_id=?`, accountID)
		return true
	}
	ok, raw := post("/okwhip/customer-audit/runs/create", `{"kinds":["company"],"idempotency_key":"http-run-key-000010"}`)
	if ok || !strings.Contains(string(raw), "仅管理员") {
		t.Fatalf("revoked admin must be refused: %s", raw)
	}
	if n, _ := db.GetValue(context.Background(), `SELECT count(*) FROM okwhip_customer_audit_runs`); n.Int() != 0 {
		t.Fatal("a run was committed for a revoked admin")
	}
}

// ③ D4 conditions sent by the browser reach the run scope: both fixture
// companies have no recorded country, so none is in scope and both are
// counted as unrecorded; an invalid D4 value is refused by the service.
func TestCreateRunOverHTTPCarriesD4Conditions(t *testing.T) {
	db, post := httpFixture(t)
	liveAdmin = func(context.Context, int64) bool { return true }
	ok, raw := post("/okwhip/customer-audit/runs/create", `{"kinds":["company"],"countries":["US"],"company_type_labels":["Pastry supply"],"products":["cream chargers"],"idempotency_key":"http-run-key-d4-0001"}`)
	if !ok {
		t.Fatalf("D4 create was rejected: %s", raw)
	}
	row, _ := db.GetOne(context.Background(), `SELECT total,scope->'recorded'->>'countries' AS countries,snapshot->'company'->>'recorded_unknown' AS unknown FROM okwhip_customer_audit_runs`)
	if row["total"].Int() != 0 || row["countries"].String() != `["US"]` || row["unknown"].Int() != 2 {
		t.Fatalf("D4 conditions not applied: %v", row.Map())
	}
	if ok, raw := post("/okwhip/customer-audit/runs/create", `{"kinds":["company"],"company_types":["not_a_type"],"idempotency_key":"http-run-key-d4-0002"}`); ok {
		t.Fatalf("invalid company type accepted: %s", raw)
	}
}
