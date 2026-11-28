package okwhip_unsubscribe_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	legacyController "billionmail-core/internal/controller/batch_mail"
	"billionmail-core/internal/controller/middleware"
	controller "billionmail-core/internal/controller/okwhip_unsubscribe"
	"billionmail-core/internal/service/middlewares"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/routes"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	"billionmail-core/internal/service/okwhip/webhook"
	"billionmail-core/internal/service/rbac"
	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

type fixture struct {
	requests atomic.Int64
	db       gdb.DB
	origin   string
	store    *unsubscribe.Store
	logDir   string
}

func newFixture(t *testing.T) *fixture { return newFixtureLogging(t, false) }

func newFixtureLogging(t *testing.T, logging bool) *fixture {
	t.Helper()
	if os.Getenv("U2_TEST_POSTGRES") != "true" {
		t.Skip("set U2_TEST_POSTGRES=true for isolated HTTP/PG fixture")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_U2_PUBLIC_ORIGIN", "https://unsubscribe.example.invalid")
	ctx := context.Background()
	node := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(node)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("u2_public_%d", time.Now().UnixNano())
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
		_, err := admin.Exec(ctx, `DROP SCHEMA "`+schema+`" CASCADE`)
		if err != nil {
			t.Error(err)
		}
		_ = admin.Close(ctx)
	})
	f := &fixture{db: db, store: unsubscribe.New(db)}
	statements := append(suppression.SchemaStatements(), unsubscribe.SchemaStatements()...)
	statements = append(statements, webhook.SchemaStatements()...)
	statements = append(statements,
		`CREATE TABLE bm_contacts(id BIGSERIAL PRIMARY KEY,email TEXT,group_id BIGINT,active INT)`,
		`CREATE TABLE bm_contact_groups(id BIGSERIAL PRIMARY KEY,name TEXT,send_unsubscribe_email INT DEFAULT 0,unsubscribe_mail_html TEXT DEFAULT '',unsubscribe_subject TEXT DEFAULT '',unsubscribe_redirect_url TEXT DEFAULT '')`,
		`CREATE TABLE api_templates(id BIGSERIAL PRIMARY KEY,group_id BIGINT)`,
		`CREATE TABLE unsubscribe_records(id BIGSERIAL PRIMARY KEY,email TEXT,group_id BIGINT,template_id BIGINT,task_id BIGINT,unsubscribe_time BIGINT)`,
		`CREATE TABLE bm_options(name TEXT PRIMARY KEY,value TEXT)`,
		`INSERT INTO bm_options VALUES ('unsubscribe_jwt_secret','synthetic-persisted-legacy-key')`,
		`INSERT INTO bm_contact_groups(id,name) VALUES (1,'first'),(2,'second')`,
		`INSERT INTO api_templates(id,group_id) VALUES (11,1),(12,2)`)
	for _, statement := range statements {
		f.exec(t, statement)
	}
	catalog, err := authz.FromControllers(routes.Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	server := g.Server(schema)
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	if logging {
		f.logDir = t.TempDir()
		server.SetLogPath(f.logDir)
		server.SetLogStdout(false)
		server.SetAccessLogEnabled(true)
		server.SetErrorLogEnabled(true)
		server.SetErrorStack(true)
	}
	server.Use(middleware.UnsubscribePrivacy)
	server.Use(middleware.IPWhitelist)
	jwt := &rbac.JWTService{Secret: "synthetic-public-never-required-key", AccessExpiry: time.Hour}
	server.Group("/api", func(group *ghttp.RouterGroup) {
		group.Middleware(jwt.JWTAuthMiddleware, middlewares.NewRBACMiddleware(catalog).PermissionCheck, middlewares.HandleApiResponse)
		group.Bind(controller.NewV1(), legacyController.NewV1())
	})
	if err = server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown() })
	f.origin = fmt.Sprintf("http://127.0.0.1:%d", server.GetListenedPort())
	return f
}
func (f *fixture) exec(t *testing.T, sql string, args ...interface{}) {
	t.Helper()
	if _, err := f.db.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}
func (f *fixture) count(t *testing.T, sql string, args ...interface{}) int {
	t.Helper()
	n, err := f.db.GetCount(context.Background(), sql, args...)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
func (f *fixture) issue(t *testing.T, email string, group int64) unsubscribe.Link {
	t.Helper()
	link, err := f.store.Issue(context.Background(), unsubscribe.Reference{Recipient: email, GroupID: group, APITemplateID: 11, Provenance: "api"})
	if err != nil {
		t.Fatal(err)
	}
	return link
}
func (f *fixture) request(t *testing.T, method, path, contentType, body string) (int, string, http.Header) {
	t.Helper()
	req, err := http.NewRequest(method, f.origin+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("X-Forwarded-For", fmt.Sprintf("198.51.100.%d", f.requests.Add(1)))
	req.Header.Set("X-Real-IP", "203.0.113.99")
	response, err := (&http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, string(raw), response.Header
}
