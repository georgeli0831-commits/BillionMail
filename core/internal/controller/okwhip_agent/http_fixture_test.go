package okwhip_agent_test

import (
	controller "billionmail-core/internal/controller/okwhip_agent"
	"billionmail-core/internal/service/middlewares"
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/routes"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/public"
	"billionmail-core/internal/service/rbac"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/os/gsession"
)

const ownerBase = "/api/okwhip/v1/mcp/"

type ownerResponse struct {
	Success bool            `json:"success"`
	Code    int             `json:"code"`
	Data    json.RawMessage `json:"data"`
}
type databaseCounts struct{ accounts, tokens, ownerAudit, bindings, calls int }
type ownerFixture struct {
	db        gdb.DB
	origin    string
	jwt       map[string]string
	bootstrap agent.IssuedToken
	store     *agent.Store
}

func ownerFixtureDB(t *testing.T) gdb.DB {
	t.Helper()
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
	schema := fmt.Sprintf("um_owner_http_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	node.Namespace = schema
	if err := gdb.SetConfig(gdb.Config{"default": {node}}); err != nil {
		t.Fatal(err)
	}
	db := g.DB()
	t.Cleanup(func() {
		_ = db.Close(ctx)
		if _, err := admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`); err != nil {
			t.Error(err)
		}
		_ = admin.Close(ctx)
	})
	return db
}

func originalOwnerRBAC(t *testing.T) []string {
	t.Helper()
	tree, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "..", "service", "database_initialization", "rbac.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var ddl []string
	ast.Inspect(tree, func(node ast.Node) bool {
		assignment, ok := node.(*ast.AssignStmt)
		if !ok || len(assignment.Lhs) != 1 || len(assignment.Rhs) != 1 {
			return true
		}
		name, ok := assignment.Lhs[0].(*ast.Ident)
		if !ok || name.Name != "rbacSQLList" {
			return true
		}
		for _, item := range assignment.Rhs[0].(*ast.CompositeLit).Elts {
			value, err := strconv.Unquote(item.(*ast.BasicLit).Value)
			if err != nil {
				t.Fatal(err)
			}
			ddl = append(ddl, value)
		}
		return false
	})
	if len(ddl) != 5 {
		t.Fatal("production RBAC inventory changed", len(ddl))
	}
	return ddl
}

func newOwnerFixture(t *testing.T, enabled bool) *ownerFixture {
	t.Helper()
	if os.Getenv("UM_TEST_POSTGRES") != "true" {
		t.Skip("set UM_TEST_POSTGRES=true with shared PG fixture lease")
	}
	for _, key := range []string{"BILLIONMAIL_OKWHIP_MCP_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(key, "true")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_BM1_ENABLED", "false")
	t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", "false")
	t.Setenv("BILLIONMAIL_OKWHIP_MCP_AGENT_PORT", "")
	f := &ownerFixture{db: ownerFixtureDB(t), jwt: map[string]string{}}
	f.store = agent.NewStore(f.db)
	ctx := context.Background()
	for _, statement := range originalOwnerRBAC(t) {
		f.exec(t, statement)
	}
	for _, statement := range suppression.SchemaStatements() {
		f.exec(t, statement)
	}
	if err := f.db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error { return agent.InitializeTx(ctx, tx) }); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `CREATE TABLE bm_options(name TEXT PRIMARY KEY,value TEXT NOT NULL)`)
	f.exec(t, `INSERT INTO bm_options(name,value) VALUES ('language','zh')`)
	f.exec(t, `INSERT INTO role(role_name,status) VALUES ('admin',1),('readonly',1)`)
	signing := &rbac.JWTService{Secret: "synthetic-um-owner-http-signing-key", AccessExpiry: time.Hour}
	var ownerID int64
	for _, user := range []struct {
		name, role string
		active     int
	}{{"admin", "admin", 1}, {"readonly", "readonly", 1}, {"inactive", "admin", 0}} {
		row, err := f.db.GetOne(ctx, `INSERT INTO account(username,password,email,status) VALUES (?,'!synthetic','',?) RETURNING account_id`, "fixture-"+user.name, user.active)
		if err != nil {
			t.Fatal(err)
		}
		id := row["account_id"].Int64()
		if user.name == "admin" {
			ownerID = id
		}
		f.exec(t, `INSERT INTO account_role(account_id,role_id) SELECT ?,role_id FROM role WHERE role_name=?`, id, user.role)
		f.jwt[user.name], _, err = signing.GenerateApiToken(id, user.name, []string{"admin"})
		if err != nil {
			t.Fatal(err)
		}
	}
	var err error
	f.bootstrap, err = f.store.Issue(ctx, authz.Principal{Channel: "ui", AccountID: ownerID}, agent.IssueInput{ClientID: "fixture-bootstrap", Scopes: []string{"suppression_check"}, Confirm: true, IdempotencyKey: "fixture-bootstrap-owner"})
	if err != nil {
		t.Fatal(err)
	}
	f.jwt["agent"], _, err = signing.GenerateApiToken(f.bootstrap.AccountID, "fixture-agent", []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	f.jwt["raw-mcp"] = f.bootstrap.Token
	previousRoot := public.ROOT_PATH
	public.ROOT_PATH, err = filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	public.RemoveCache("language")
	t.Cleanup(func() {
		public.ROOT_PATH = previousRoot
		public.RemoveCache("language")
		for _, id := range []int{1, 2, 3, 4} {
			public.RemoveCache(fmt.Sprintf("ACCOUNT_ROLES_%d", id))
		}
	})
	t.Setenv("BILLIONMAIL_OKWHIP_MCP_ENABLED", strconv.FormatBool(enabled))
	catalog, err := authz.FromControllers(routes.Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []authz.Endpoint{{Method: "GET", Path: ownerBase + "clients"}, {Method: "POST", Path: ownerBase + "issue"}, {Method: "POST", Path: ownerBase + "revoke"}} {
		if catalog.Contains(endpoint.Method, endpoint.Path) != enabled || authz.Exempt(endpoint.Method, endpoint.Path) || authz.LegacyExempt(endpoint.Path) {
			t.Fatal("owner API registration or public exemption", endpoint)
		}
	}
	server := g.Server(fmt.Sprintf("um-owner-http-%d", time.Now().UnixNano()))
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	server.SetLogPath(t.TempDir())
	server.SetLogStdout(false)
	server.SetAccessLogEnabled(false)
	server.SetErrorLogEnabled(false)
	server.SetSessionStorage(gsession.NewStorageMemory())
	server.Group("/api", func(group *ghttp.RouterGroup) {
		group.Middleware(signing.JWTAuthMiddleware, middlewares.NewRBACMiddleware(catalog).PermissionCheck, middlewares.HandleApiResponse)
		if enabled {
			group.Bind(controller.NewV1())
		}
	})
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown() })
	f.origin = fmt.Sprintf("http://127.0.0.1:%d", server.GetListenedPort())
	return f
}

func (f *ownerFixture) exec(t *testing.T, query string, args ...interface{}) {
	t.Helper()
	if _, err := f.db.Exec(context.Background(), query, args...); err != nil {
		t.Fatal("fixture SQL failed")
	}
}
func (f *ownerFixture) count(t *testing.T, query string) int {
	t.Helper()
	n, err := f.db.GetCount(context.Background(), query)
	if err != nil {
		t.Fatal("fixture count failed")
	}
	return n
}
func (f *ownerFixture) counts(t *testing.T) databaseCounts {
	return databaseCounts{f.count(t, `SELECT COUNT(*) FROM account`), f.count(t, `SELECT COUNT(*) FROM okwhip_agent_tokens`), f.count(t, `SELECT COUNT(*) FROM okwhip_agent_owner_audit`), f.count(t, `SELECT COUNT(*) FROM account_role`), f.count(t, `SELECT COUNT(*) FROM okwhip_agent_calls`)}
}
func bodyJSON(t *testing.T, value interface{}) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal("fixture JSON failed")
	}
	return string(raw)
}

// Tests switch between synthetic API credentials in a single isolated DB.
// Never register a raw MCP bearer or a request-supplied header as an API JWT.
func (f *ownerFixture) apiJWT(t *testing.T, role string) string {
	t.Helper()
	token := f.jwt[role]
	if token != "" && role != "raw-mcp" {
		f.exec(t, `INSERT INTO bm_options(name,value) VALUES ('API_TOKEN',?)
 ON CONFLICT (name) DO UPDATE SET value=excluded.value`, token)
	}
	return token
}

func (f *ownerFixture) request(t *testing.T, method, action, role, body string, extra map[string]string) (int, ownerResponse, http.Header) {
	t.Helper()
	req, err := http.NewRequest(method, f.origin+ownerBase+action, strings.NewReader(body))
	if err != nil {
		t.Fatal("fixture request failed")
	}
	req.Header.Set("Content-Type", "application/json")
	if role != "" {
		req.Header.Set("Authorization", "Bearer "+f.apiJWT(t, role))
	}
	for name, value := range extra {
		req.Header.Set(name, value)
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		t.Fatal("fixture HTTP failed")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		t.Fatal("fixture response failed")
	}
	var reply ownerResponse
	if len(raw) > 0 && strings.Contains(resp.Header.Get("Content-Type"), "application/json") {
		if json.Unmarshal(raw, &reply) != nil {
			t.Fatal("invalid fixture JSON response")
		}
	} else if resp.StatusCode == 200 {
		t.Fatal("expected JSON response")
	}
	return resp.StatusCode, reply, resp.Header.Clone()
}
func issueInput(client, key string) agent.IssueInput {
	return agent.IssueInput{ClientID: client, Scopes: []string{"suppression_check", "suppression_add"}, Confirm: true, IdempotencyKey: key}
}
