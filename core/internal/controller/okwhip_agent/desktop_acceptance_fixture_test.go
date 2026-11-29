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
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/os/gsession"
)

// This fixture deliberately does not call Store.Issue. Only the owner's UI
// action may create credentials for either real desktop client.
func newDesktopOwnerFixture(t *testing.T) *ownerFixture {
	t.Helper()
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_MCP_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(flag, "true")
	}
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_BM1_ENABLED", "BILLIONMAIL_OKWHIP_BM2_ENABLED", "BILLIONMAIL_OKWHIP_U2_ENABLED"} {
		t.Setenv(flag, "false")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_MCP_AGENT_PORT", "18951")
	f := &ownerFixture{db: ownerFixtureDB(t), jwt: map[string]string{}}
	f.store = agent.NewStore(f.db)
	ctx := context.Background()
	for _, statement := range originalOwnerRBAC(t) {
		f.exec(t, statement)
	}
	for _, statement := range suppression.SchemaStatements() {
		f.exec(t, statement)
	}
	if f.db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error { return agent.InitializeTx(ctx, tx) }) != nil {
		t.Fatal("desktop agent schema initialization failed")
	}
	// Load the same synthetic task-7 inventory as the real Go/PG SDK fixture;
	// there is no copied business query or alternate application service here.
	for _, statement := range desktopStatisticFixture(t) {
		f.exec(t, statement)
	}
	f.exec(t, `INSERT INTO bm_options(name,value) VALUES ('language','zh')`)
	f.exec(t, `INSERT INTO role(role_name,status) VALUES ('admin',1)`)
	row, err := f.db.GetOne(ctx, `INSERT INTO account(username,password,email,status) VALUES ('synthetic-desktop-owner','!synthetic-no-login','',1) RETURNING account_id`)
	if err != nil {
		t.Fatal("desktop synthetic owner initialization failed")
	}
	id := row["account_id"].Int64()
	f.exec(t, `INSERT INTO account_role(account_id,role_id) SELECT ?,role_id FROM role WHERE role_name='admin'`, id)
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		t.Fatal("desktop synthetic signing key initialization failed")
	}
	signing := &rbac.JWTService{Secret: hex.EncodeToString(secret), AccessExpiry: 4 * time.Hour}
	// ApiToken avoids adding Redis to this isolated fixture. JWT middleware still
	// resolves the current active account and DB role for every owner request.
	f.jwt["admin"], _, err = signing.GenerateApiToken(id, "synthetic-desktop-owner", []string{"admin"})
	if err != nil {
		t.Fatal("desktop synthetic UI session initialization failed")
	}
	previousRoot := public.ROOT_PATH
	public.ROOT_PATH, err = filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal("desktop fixture root unavailable")
	}
	public.RemoveCache("language")
	t.Cleanup(func() { public.ROOT_PATH = previousRoot; public.RemoveCache("language") })
	catalog, err := authz.FromControllers(routes.Controllers()...)
	if err != nil {
		t.Fatal("desktop owner route catalog unavailable")
	}
	server := g.Server(fmt.Sprintf("um-desktop-owner-%d", time.Now().UnixNano()))
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	server.SetLogPath(t.TempDir())
	server.SetLogStdout(false)
	server.SetAccessLogEnabled(false)
	server.SetErrorLogEnabled(false)
	server.SetSessionStorage(gsession.NewStorageMemory())
	server.Group("/api", func(group *ghttp.RouterGroup) {
		group.Middleware(signing.JWTAuthMiddleware, middlewares.NewRBACMiddleware(catalog).PermissionCheck, middlewares.HandleApiResponse)
		group.Bind(controller.NewV1())
	})
	if server.Start() != nil {
		t.Fatal("desktop owner listener failed")
	}
	t.Cleanup(func() { _ = server.Shutdown() })
	f.origin = fmt.Sprintf("http://127.0.0.1:%d", server.GetListenedPort())
	if clients := f.list(t); len(clients.Clients) != 0 || len(clients.AvailableScopes) != 5 {
		t.Fatal("desktop fixture must start without MCP credentials")
	}
	return f
}

func desktopStatisticFixture(t *testing.T) []string {
	t.Helper()
	path := filepath.Join("..", "..", "service", "okwhip", "agenthttp", "fixture_test.go")
	tree, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatal("desktop statistics fixture source unavailable")
	}
	var result []string
	for _, declaration := range tree.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Name.Name != "statisticFixture" {
			continue
		}
		if function.Body == nil || len(function.Body.List) != 1 {
			t.Fatal("desktop statistics fixture shape changed")
		}
		returned, ok := function.Body.List[0].(*ast.ReturnStmt)
		if !ok || len(returned.Results) != 1 {
			t.Fatal("desktop statistics fixture shape changed")
		}
		list, ok := returned.Results[0].(*ast.CompositeLit)
		if !ok {
			t.Fatal("desktop statistics fixture shape changed")
		}
		for _, item := range list.Elts {
			literal, ok := item.(*ast.BasicLit)
			if !ok {
				t.Fatal("desktop statistics fixture must contain SQL literals")
			}
			statement, err := strconv.Unquote(literal.Value)
			if err != nil {
				t.Fatal("desktop statistics fixture literal invalid")
			}
			result = append(result, statement)
		}
	}
	if len(result) == 0 {
		t.Fatal("desktop statistics fixture inventory missing")
	}
	return result
}

func desktopPrivateManifest(t *testing.T, f *ownerFixture) string {
	t.Helper()
	directory, err := os.MkdirTemp("", "um-desktop-private-")
	if err != nil {
		t.Fatal("desktop private session directory unavailable")
	}
	t.Cleanup(func() { _ = os.RemoveAll(directory) })
	path := filepath.Join(directory, "session.json")
	raw, err := json.Marshal(map[string]string{"owner_origin": f.origin, "admin_jwt": f.jwt["admin"]})
	if err != nil || os.WriteFile(path, raw, 0600) != nil {
		t.Fatal("desktop private session manifest unavailable")
	}
	return path
}

// This is count-only local operational evidence, never proof of which desktop
// originated a call. Real client use and cross-read still need explicit review.
func desktopPublicStatus(t *testing.T, f *ownerFixture, directory, status string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	count := func(query string) int {
		n, err := f.db.GetCount(ctx, query)
		if err != nil {
			t.Fatal("desktop public status sampling failed")
		}
		return n
	}
	value := map[string]interface{}{
		"status": status, "synthetic_only": true, "desktop_clients_verified": false,
		"updated_at":             time.Now().UTC().Format(time.RFC3339),
		"token_count":            count(`SELECT COUNT(*) FROM okwhip_agent_tokens`),
		"successful_call_count":  count(`SELECT COUNT(*) FROM okwhip_agent_calls WHERE status='success'`),
		"other_call_count":       count(`SELECT COUNT(*) FROM okwhip_agent_calls WHERE status<>'success'`),
		"suppression_rule_count": count(`SELECT COUNT(*) FROM okwhip_suppressions`),
	}
	raw, err := json.MarshalIndent(value, "", "  ")
	path := filepath.Join(directory, "desktop-public-status.json")
	if err != nil || os.WriteFile(path+".tmp", append(raw, '\n'), 0600) != nil || os.Rename(path+".tmp", path) != nil {
		t.Fatal("desktop public status unavailable")
	}
}
