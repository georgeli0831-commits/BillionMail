package okwhip_suppression_test

import (
	controller "billionmail-core/internal/controller/okwhip_suppression"
	"billionmail-core/internal/service/middlewares"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/routes"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/rbac"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

type httpFixture struct {
	db     gdb.DB
	origin string
	tokens map[string]string
}

func newHTTPFixture(t *testing.T) *httpFixture {
	t.Helper()
	if os.Getenv("U1_TEST_POSTGRES") != "true" {
		t.Skip("set U1_TEST_POSTGRES=true for synthetic local HTTP + PostgreSQL")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM1_ENABLED", "false")
	ctx := context.Background()
	config := gdb.ConfigNode{Type: "pgsql", Host: "127.0.0.1", Port: "25439", User: "bm1_fixture", Pass: "synthetic-bm1-local-only", Name: "bm1_fixture"}
	admin, err := gdb.New(config)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("u1_http_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatal(err)
	}
	config.Namespace = schema
	if err = gdb.SetConfig(gdb.Config{"default": {config}}); err != nil {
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
	statements := append(suppression.SchemaStatements(),
		`CREATE TABLE account(account_id BIGINT PRIMARY KEY,status INT)`,
		`CREATE TABLE role(role_id BIGINT PRIMARY KEY,role_name TEXT,status INT)`,
		`CREATE TABLE account_role(account_id BIGINT,role_id BIGINT)`,
		`INSERT INTO account VALUES (1,1),(2,1),(3,0)`,
		`INSERT INTO role VALUES (1,'admin',1),(2,'readonly',1)`,
		`INSERT INTO account_role VALUES (1,1),(2,2),(3,1)`)
	for _, statement := range statements {
		if _, err = db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	catalog, err := authz.FromControllers(routes.Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	f := &httpFixture{db: db, tokens: map[string]string{}}
	jwt := &rbac.JWTService{Secret: "synthetic-u1-local-signing-key", AccessExpiry: time.Hour}
	for index, role := range []string{"admin", "readonly", "inactive"} {
		f.tokens[role], _, err = jwt.GenerateApiToken(int64(index+1), role, []string{"admin"})
		if err != nil {
			t.Fatal(err)
		}
	}
	server := g.Server(fmt.Sprintf("u1-http-%d", time.Now().UnixNano()))
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	server.Group("/api", func(group *ghttp.RouterGroup) {
		group.Middleware(jwt.JWTAuthMiddleware, middlewares.NewRBACMiddleware(catalog).PermissionCheck, middlewares.HandleApiResponse)
		group.Bind(controller.NewV1())
	})
	if err = server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown() })
	f.origin = fmt.Sprintf("http://127.0.0.1:%d", server.GetListenedPort())
	return f
}

func (f *httpFixture) request(t *testing.T, method, path, role string, body interface{}) (int, map[string]interface{}) {
	t.Helper()
	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(method, f.origin+path, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	if role != "" {
		request.Header.Set("Authorization", "Bearer "+f.tokens[role])
	}
	response, err := (&http.Client{Timeout: 10 * time.Second}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	result := map[string]interface{}{}
	if len(raw) > 0 && json.Unmarshal(raw, &result) != nil {
		t.Fatalf("unexpected response %d %q", response.StatusCode, raw)
	}
	return response.StatusCode, result
}
