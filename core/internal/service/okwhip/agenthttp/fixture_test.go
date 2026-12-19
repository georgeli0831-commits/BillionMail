package agenthttp

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/public"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

type httpFixture struct {
	db            gdb.DB
	server        *httptest.Server
	owner         authz.Principal
	first, second agent.IssuedToken
}

func newHTTPFixture(t *testing.T) *httpFixture {
	return newHTTPFixturePrefix(t, "um_http")
}

func newHTTPFixturePrefix(t *testing.T, prefix string) *httpFixture {
	t.Helper()
	if os.Getenv("UM_TEST_POSTGRES") != "true" {
		t.Skip("isolated PG opt-in required")
	}
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_MCP_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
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
	schema := fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	if _, err = admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	node.Namespace = schema
	if err = gdb.SetConfig(gdb.Config{"default": {node}}); err != nil {
		t.Fatal(err)
	}
	db := g.DB()
	previousRoot := public.ROOT_PATH
	public.ROOT_PATH, err = filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	public.RemoveCache("language")
	t.Cleanup(func() { public.ROOT_PATH = previousRoot; public.RemoveCache("language") })
	t.Cleanup(func() {
		_ = db.Close(ctx)
		_, err := admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`)
		if err != nil {
			t.Error(err)
		}
		_ = admin.Close(ctx)
	})
	f := &httpFixture{db: db}
	for _, statement := range originalRBAC(t) {
		f.exec(t, statement)
	}
	if err = db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error { return agent.InitializeTx(ctx, tx) }); err != nil {
		t.Fatal(err)
	}
	for _, statement := range suppression.SchemaStatements() {
		f.exec(t, statement)
	}
	f.exec(t, `INSERT INTO role(role_name,status) VALUES ('admin',1)`)
	row, err := db.GetOne(ctx, `INSERT INTO account(username,password,email,status) VALUES ('synthetic-owner','!no-login','',1) RETURNING account_id`)
	if err != nil {
		t.Fatal(err)
	}
	f.owner = authz.Principal{Channel: "ui", AccountID: row["account_id"].Int64()}
	f.exec(t, `INSERT INTO account_role(account_id,role_id) SELECT ?,role_id FROM role WHERE role_name='admin'`, f.owner.AccountID)
	f.first = f.issue(t, "engineering-http")
	f.second = f.issue(t, "engineering-stdio")
	for _, statement := range statisticFixture() {
		f.exec(t, statement)
	}
	f.server = httptest.NewUnstartedServer(nil)
	f.server.Config.Handler = Handler(db, f.server.Listener.Addr().String())
	f.server.Start()
	t.Cleanup(f.server.Close)
	return f
}

func originalRBAC(t *testing.T) []string {
	t.Helper()
	tree, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "..", "database_initialization", "rbac.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var result []string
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
			raw, err := strconv.Unquote(item.(*ast.BasicLit).Value)
			if err != nil {
				t.Fatal(err)
			}
			result = append(result, raw)
		}
		return false
	})
	if len(result) != 5 {
		t.Fatal("original RBAC inventory changed")
	}
	return result
}

func statisticFixture() []string {
	return []string{
		`CREATE TABLE bm_options(name TEXT PRIMARY KEY,value TEXT)`,
		`CREATE TABLE api_templates(id BIGINT PRIMARY KEY,create_time BIGINT)`,
		`CREATE TABLE api_mail_logs(id BIGINT PRIMARY KEY,api_id BIGINT,message_id TEXT,status INT)`,
		`CREATE TABLE mailstat_message_ids(message_id TEXT,postfix_message_id TEXT)`,
		`CREATE TABLE mailstat_send_mails(postfix_message_id TEXT,status TEXT,dsn TEXT,log_time_millis BIGINT)`,
		`CREATE TABLE mailstat_opened(postfix_message_id TEXT,campaign_id BIGINT,log_time_millis BIGINT)`,
		`CREATE TABLE mailstat_clicked(postfix_message_id TEXT,campaign_id BIGINT,log_time_millis BIGINT)`,
		`CREATE TABLE email_tasks(id BIGINT PRIMARY KEY,tag_ids TEXT)`,
		`CREATE TABLE recipient_info(id BIGINT PRIMARY KEY,task_id BIGINT,is_sent INT,sent_time BIGINT)`,
		`INSERT INTO email_tasks VALUES (7,'[]')`, `INSERT INTO api_templates VALUES (1,100)`,
		`INSERT INTO api_mail_logs VALUES (1,1,'msg-a',2)`,
		`INSERT INTO mailstat_message_ids VALUES ('msg-a','a')`,
		`INSERT INTO mailstat_send_mails VALUES ('a','sent','2.0.0',120000),('b','bounced','5.0.0',180000)`,
		`INSERT INTO mailstat_opened VALUES ('a',1000000001,120000)`,
		`INSERT INTO mailstat_clicked VALUES ('a',1000000001,130000)`,
		`INSERT INTO recipient_info VALUES (1,7,1,120),(2,7,3,0)`,
		`INSERT INTO okwhip_suppressed_dispatch(kind,item_id,recipient,suppression_key,created_at) VALUES ('campaign',2,'blocked@example.invalid','email:blocked@example.invalid',130)`,
	}
}

func (f *httpFixture) exec(t *testing.T, query string, args ...interface{}) {
	t.Helper()
	if _, err := f.db.Exec(context.Background(), query, args...); err != nil {
		t.Fatal(err)
	}
}
func (f *httpFixture) count(t *testing.T, query string, args ...interface{}) int {
	t.Helper()
	n, err := f.db.GetCount(context.Background(), query, args...)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
func (f *httpFixture) issue(t *testing.T, client string) agent.IssuedToken {
	t.Helper()
	scopes := []string{}
	for _, action := range authz.AvailableAgentActions() {
		// These fixtures intentionally model the pre-batch token contract.
		// New batch and mail-health scopes require explicit issuance.
		if action == authz.SourcingBatchesList || action == authz.SourcingBatchCompanies || action == authz.MailHealthSummary {
			continue
		}
		scopes = append(scopes, string(action))
	}
	issued, err := agent.NewStore(f.db).Issue(context.Background(), f.owner, agent.IssueInput{ClientID: client, Scopes: scopes, Confirm: true, IdempotencyKey: "synthetic-issue-" + client})
	if err != nil {
		t.Fatal(err)
	}
	return issued
}
func (f *httpFixture) request(t *testing.T, method, path, token string, body interface{}, headers map[string]string) (int, map[string]interface{}) {
	t.Helper()
	var data string
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		data = string(raw)
	}
	req, err := http.NewRequest(method, f.server.URL+path, strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		if key == "Host" {
			req.Host = value
		} else {
			req.Header.Set(key, value)
		}
	}
	response, err := (&http.Client{Timeout: 12 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	if json.Unmarshal(raw, &result) != nil {
		t.Fatal("invalid safe response")
	}
	return response.StatusCode, result
}
