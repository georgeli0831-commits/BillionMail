package batch_mail_test

import (
	batchcontroller "billionmail-core/internal/controller/batch_mail"
	"billionmail-core/internal/service/middlewares"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/public"
	"context"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

var umStatsPaths = map[string]string{
	"task":  "/batch_mail/task/overview?start_time=100&end_time=200",
	"api":   "/batch_mail/api/overview_stats?start_time=100&end_time=200",
	"count": "/batch_mail/task/send_count?task_id=7&start_time=100&end_time=200",
}

type umStatsFixture struct {
	db     gdb.DB
	origin string
}

func newUMStatsFixture(t *testing.T) *umStatsFixture {
	t.Helper()
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("um_stats_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	node.Namespace = schema
	if err = gdb.SetConfig(gdb.Config{"default": {node}}); err != nil {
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
	f := &umStatsFixture{db: db}
	for _, statement := range append(suppression.SchemaStatements(), []string{
		`CREATE TABLE account(account_id BIGINT PRIMARY KEY,status INT)`,
		`CREATE TABLE role(role_id BIGINT PRIMARY KEY,role_name TEXT,status INT)`,
		`CREATE TABLE account_role(account_id BIGINT,role_id BIGINT)`,
		`INSERT INTO account VALUES (1,1),(2,1),(3,1)`, `INSERT INTO role VALUES (1,'admin',1),(2,'agent',1),(3,'readonly',1)`, `INSERT INTO account_role VALUES (1,1),(2,2),(3,3)`,
		`CREATE TABLE okwhip_agent_tokens(id BIGINT PRIMARY KEY,account_id BIGINT,client_id TEXT,scopes JSONB,revoked_at BIGINT,expires_at BIGINT)`,
		`INSERT INTO okwhip_agent_tokens VALUES (2,2,'synthetic-mcp','["suppression_check","suppression_add","get_task_overview","get_api_overview_stats","get_task_send_count_summary"]',0,4102444800)`,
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
		`INSERT INTO api_mail_logs VALUES (1,1,'msg-a',2),(2,1,'msg-b',3)`,
		`INSERT INTO mailstat_message_ids VALUES ('msg-a','a'),('msg-b','b')`,
		`INSERT INTO mailstat_send_mails VALUES ('a','sent','2.0.0',120000),('b','sent','2.0.0',125000),('c','bounced','5.0.0',180000),('d','deferred','4.0.0',180000)`,
		`INSERT INTO mailstat_opened VALUES ('a',1000000001,120000),('a',1000000001,130000),('b',7,180000)`,
		`INSERT INTO mailstat_clicked VALUES ('a',1000000001,130000)`,
		`INSERT INTO recipient_info VALUES (1,7,1,120),(2,7,1,125),(3,7,1,180),(4,7,3,0)`,
		`INSERT INTO okwhip_suppressed_dispatch(kind,item_id,recipient,suppression_key,created_at) VALUES ('campaign',4,'synthetic@example.invalid','email:synthetic@example.invalid',130)`,
	}...) {
		f.exec(t, statement)
	}
	oldRoot := public.ROOT_PATH
	public.ROOT_PATH, err = filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { public.ROOT_PATH = oldRoot })
	public.RemoveCache("language")
	for _, language := range []string{"en", "zh"} {
		public.RemoveCache(filepath.Join(public.ROOT_PATH, "languages", language, "server.json"))
	}
	server := g.Server("um-stats-" + schema)
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	server.Group("/api", func(group *ghttp.RouterGroup) {
		group.Middleware(func(r *ghttp.Request) {
			r.SetCtxVar("accountId", int64(1))
			r.SetCtxVar("roles", []string{"admin"})
			r.Middleware.Next()
		}, middlewares.HandleApiResponse)
		group.Bind(batchcontroller.NewV1())
	})
	if err = server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown() })
	f.origin = fmt.Sprintf("http://127.0.0.1:%d/api", server.GetListenedPort())
	return f
}

func (f *umStatsFixture) exec(t *testing.T, query string, args ...interface{}) {
	t.Helper()
	if _, err := f.db.Exec(context.Background(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func (f *umStatsFixture) empty(t *testing.T) {
	for _, table := range []string{"api_mail_logs", "mailstat_message_ids", "mailstat_send_mails", "mailstat_opened", "mailstat_clicked", "recipient_info", "okwhip_suppressed_dispatch"} {
		f.exec(t, "DELETE FROM "+table)
	}
}

func (f *umStatsFixture) request(t *testing.T, path string) []byte {
	t.Helper()
	response, err := (&http.Client{Timeout: 5 * time.Second}).Get(f.origin + path)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != 200 {
		t.Fatalf("status=%d error=%v body=%s", response.StatusCode, err, raw)
	}
	return raw
}
