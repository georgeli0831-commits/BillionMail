package authz_test

import (
	"billionmail-core/internal/service/middlewares"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/routes"
	"billionmail-core/internal/service/rbac"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type liveFixture struct {
	db      gdb.DB
	origin  string
	client  *http.Client
	tokens  map[string]string
	catalog authz.Catalog
	hits    atomic.Int64
}

func httpFixture(t *testing.T) *liveFixture {
	db := fixture(t, true)
	ctx := context.Background()
	_, err := authz.Initialize(ctx, db, func() (string, string, error) { return "fixture-admin", "synthetic-only-password", nil })
	if err != nil {
		t.Fatal(err)
	}
	execSQL(t, db, `INSERT INTO account(username,password,email,status) VALUES ('fixture-reader','synthetic-hash','',1),('fixture-legacy','synthetic-hash','',1)`)
	execSQL(t, db, `INSERT INTO account_role(account_id,role_id) SELECT a.account_id,r.role_id FROM account a,role r WHERE a.username IN ('fixture-reader','fixture-legacy') AND r.role_name='readonly'`)
	for _, statement := range []string{
		`INSERT INTO bm_options(name,value) VALUES ('CurrentLanguage','en')`,
		`CREATE TABLE mailstat_send_mails(postfix_message_id TEXT,status TEXT,dsn TEXT,log_time_millis BIGINT)`,
		`CREATE TABLE mailstat_opened(postfix_message_id TEXT,campaign_id BIGINT,log_time_millis BIGINT)`,
		`CREATE TABLE mailstat_clicked(postfix_message_id TEXT,campaign_id BIGINT,log_time_millis BIGINT)`,
		`CREATE TABLE mailstat_message_ids(message_id TEXT,postfix_message_id TEXT)`,
		`CREATE TABLE api_templates(id SERIAL PRIMARY KEY,create_time INT,api_key TEXT,active INT)`,
		`CREATE TABLE api_mail_logs(id SERIAL PRIMARY KEY,api_id INT,message_id TEXT,status INT)`,
		`CREATE TABLE email_tasks(id INT PRIMARY KEY,tag_ids TEXT)`,
		`CREATE TABLE recipient_info(task_id INT,is_sent INT,sent_time BIGINT)`,
		`CREATE TABLE bm_contacts(id SERIAL PRIMARY KEY,email TEXT)`,
		`CREATE TABLE operation_log(id SERIAL PRIMARY KEY)`,
		`INSERT INTO mailstat_send_mails VALUES ('fixture-one','sent','2.0.0',1700000000000),('fixture-two','bounced','5.0.0',1700000000000)`,
		`INSERT INTO mailstat_opened VALUES ('fixture-one',1000000001,1700000000000)`,
		`INSERT INTO mailstat_clicked VALUES ('fixture-one',1000000001,1700000000000)`,
		`INSERT INTO api_templates(create_time,api_key,active) VALUES (0,'synthetic-never-supplied',1)`,
		`INSERT INTO email_tasks VALUES (7,'[]')`,
		`INSERT INTO recipient_info VALUES (7,1,1700000000),(7,1,1700000010)`,
	} {
		execSQL(t, db, statement)
	}
	controllers := routes.Controllers()
	catalog, err := authz.FromControllers(controllers...)
	if err != nil {
		t.Fatal(err)
	}
	f := &liveFixture{db: db, client: &http.Client{Timeout: 10 * time.Second}, tokens: map[string]string{}, catalog: catalog}
	jwtService := &rbac.JWTService{Secret: "synthetic-local-bm4-signing-key", AccessExpiry: time.Hour}
	for name, id := range map[string]int64{"admin": 1, "reader": 2, "legacy": 3} {
		token, _, err := jwtService.GenerateApiToken(id, name, []string{"admin"})
		if err != nil {
			t.Fatal(err)
		}
		f.tokens[name] = token
	}
	server := g.Server(fmt.Sprintf("bm4-http-%d", time.Now().UnixNano()))
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	server.Group("/api", func(group *ghttp.RouterGroup) {
		group.Middleware(jwtService.JWTAuthMiddleware)
		group.Middleware(middlewares.NewRBACMiddleware(catalog).PermissionCheck)
		group.Middleware(func(r *ghttp.Request) {
			// Only the three aggregate reads and invalid-key sends execute production
			// handlers. Every other allowed route stops at a side-effect-free sentinel.
			actual := authz.IsReadonly(r.Method, r.URL.Path) || strings.Contains(r.URL.Path, "/batch_mail/api/send") || r.URL.Path == "/api/batch_mail/api/batch_send" || r.URL.Path == "/api/okwhip/v1/send_many"
			if actual {
				r.Middleware.Next()
				return
			}
			f.hits.Add(1)
			r.Response.WriteJson(g.Map{"code": 0, "sentinel": true, "roles": r.GetCtxVar("roles", []string{}).Strings()})
		})
		group.Middleware(middlewares.HandleApiResponse)
		group.Bind(controllers...)
		group.GET("/bm4-unlisted", func(r *ghttp.Request) { f.hits.Add(1); r.Response.Write("unexpected") })
		group.GET("/login", func(r *ghttp.Request) { f.hits.Add(1); r.Response.Write("unexpected wrong method") })
	})
	if err = server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown() })
	f.origin = fmt.Sprintf("http://127.0.0.1:%d", server.GetListenedPort())
	return f
}

func (f *liveFixture) responseBytes(t *testing.T, method, path, role string, body interface{}) (int, []byte) {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(method, f.origin+path, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	if role != "" {
		// API JWTs are checked against the active credential on each request.
		execSQL(t, f.db, `INSERT INTO bm_options(name,value) VALUES ('API_TOKEN',?)
 ON CONFLICT (name) DO UPDATE SET value=excluded.value`, f.tokens[role])
		request.Header.Set("Authorization", "Bearer "+f.tokens[role])
	}
	response, err := f.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, raw
}

func (f *liveFixture) request(t *testing.T, method, path, role string, body interface{}) (int, map[string]interface{}) {
	t.Helper()
	status, raw := f.responseBytes(t, method, path, role, body)
	var result map[string]interface{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatalf("%s %s returned %d %q", method, path, status, raw)
		}
	}
	return status, result
}

func aggregatePath(path string) string { return path + "?task_id=7&start_time=1&end_time=2000000000" }
