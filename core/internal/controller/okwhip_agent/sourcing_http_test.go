package okwhip_agent_test

import (
	"billionmail-core/internal/controller/middleware"
	acquisitioncontroller "billionmail-core/internal/controller/okwhip_acquisition"
	aicontroller "billionmail-core/internal/controller/okwhip_ai"
	mailprovidercontroller "billionmail-core/internal/controller/okwhip_mail_provider"
	searchcontroller "billionmail-core/internal/controller/okwhip_search"
	sourcingcontroller "billionmail-core/internal/controller/okwhip_sourcing"
	suppressioncontroller "billionmail-core/internal/controller/okwhip_suppression"
	whatsappcontroller "billionmail-core/internal/controller/okwhip_whatsapp"
	"billionmail-core/internal/service/middlewares"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/routes"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingai"
	"billionmail-core/internal/service/okwhip/sourcingconsole"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"billionmail-core/internal/service/okwhip/whatsappacquire"
	"billionmail-core/internal/service/okwhip/whatsapptransfer"
	"billionmail-core/internal/service/rbac"
	"fmt"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/os/gsession"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

const sourcingBase = "/api/okwhip/v1/sourcing/"

func newSourcingOwnerFixture(t *testing.T) *ownerFixture {
	t.Helper()
	t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "true")
	f := newOwnerFixture(t, false) // No MCP listener; the UI fixture cannot send mail.
	f.exec(t, `CREATE TABLE bm_contact_groups(id BIGINT PRIMARY KEY,name TEXT)`)
	f.exec(t, `INSERT INTO bm_contact_groups VALUES(1,'合成餐饮分组')`)
	f.exec(t, `CREATE TABLE bm_contacts(id BIGSERIAL PRIMARY KEY,email TEXT NOT NULL,group_id BIGINT NOT NULL,active INT NOT NULL DEFAULT 1,status INT NOT NULL DEFAULT 1,create_time BIGINT,UNIQUE(group_id,email))`)
	for _, statement := range sourcing.SchemaStatements() {
		f.exec(t, statement)
	}
	if sourcingsearch.Enabled() {
		for _, statement := range append(sourcingsearch.SchemaStatements(), sourcingsearch.DiscoverySchemaStatements()...) {
			f.exec(t, statement)
		}
	}
	if sourcingai.Enabled() {
		for _, statement := range sourcingai.SchemaStatements() {
			f.exec(t, statement)
		}
	}
	if whatsapp.Enabled() {
		for _, statement := range whatsapp.SchemaStatements() {
			f.exec(t, statement)
		}
	}
	if authz.WhatsAppAcquisitionAvailable() {
		for _, statement := range append(whatsappacquire.SchemaStatements(), whatsapptransfer.SchemaStatements()...) {
			f.exec(t, statement)
		}
	}
	signing := &rbac.JWTService{Secret: "synthetic-um-owner-http-signing-key", AccessExpiry: time.Hour}
	catalog, err := authz.FromControllers(routes.Controllers()...)
	if err != nil {
		t.Fatal("U3 route catalog unavailable")
	}
	server := g.Server(fmt.Sprintf("u3-owner-http-%d", time.Now().UnixNano()))
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	server.SetLogPath(t.TempDir())
	server.SetLogStdout(false)
	server.SetAccessLogEnabled(false)
	server.SetErrorLogEnabled(false)
	server.SetSessionStorage(gsession.NewStorageMemory())
	server.Group("/api", func(group *ghttp.RouterGroup) {
		group.Middleware(signing.JWTAuthMiddleware, middlewares.NewRBACMiddleware(catalog).PermissionCheck, middlewares.HandleApiResponse)
		group.Bind(sourcingcontroller.NewV1())
		group.Bind(suppressioncontroller.NewV1())
		if os.Getenv("U3_BULK_BROWSER_PREVIEW") == "true" {
			group.Bind(mailprovidercontroller.NewV1())
		}
		if sourcingsearch.Enabled() {
			group.Bind(searchcontroller.NewV1())
		}
		if sourcingai.Enabled() {
			group.Bind(aicontroller.NewV1())
		}
		if whatsapp.Enabled() {
			group.Bind(whatsappcontroller.NewV1())
		}
		if authz.WhatsAppAcquisitionAvailable() {
			group.Bind(acquisitioncontroller.NewV1())
		}
	})
	if server.Start() != nil {
		t.Fatal("U3 listener failed")
	}
	t.Cleanup(func() { _ = server.Shutdown() })
	f.origin = fmt.Sprintf("http://127.0.0.1:%d", server.GetListenedPort())
	return f
}

func u3Config() sourcing.StrategyConfig {
	return sourcing.StrategyConfig{GroupID: 1, AllowedSources: []string{"customs", "manual"}, MaxCompanies: 1000, MaxQueries: 20, MaxPages: 20, ReviewMode: "owner", Filters: sourcing.Filters{SchemaVersion: 1, Website: "any", PublicEmail: "any"}}
}

func u3Request(t *testing.T, f *ownerFixture, action, role, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest("POST", f.origin+sourcingBase+action, strings.NewReader(body))
	if err != nil {
		t.Fatal("U3 test request failed")
	}
	req.Header.Set("Content-Type", "application/json")
	if role != "" {
		req.Header.Set("Authorization", "Bearer "+f.apiJWT(t, role))
	}
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal("U3 test transport failed")
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		t.Fatal("U3 test response failed")
	}
	return response.StatusCode, string(raw)
}

func TestAmandaComposeDraftPrivateRoutes(t *testing.T) {
	for _, name := range []string{"mail_amanda_ai_draft", "mail_amanda_compose_draft", "mail_amanda_batch_draft", "mail_amanda_schedule", "mail_amanda_followup", "mail_amanda_send_index", "mail_amanda_engagement", "mail_amanda_domain_check"} {
		if !middleware.IsAuthSecretPath(sourcingBase + "batches/" + name) {
			t.Fatal("sensitive editor route missing from request-log privacy filter")
		}
	}
}

func TestMailHealthHTTPDeniesReadonlyAndRawMCP(t *testing.T) {
	f := newSourcingOwnerFixture(t)
	for _, action := range []string{"health_status", "health_mailbox", "health_check", "health_sync", "health_event", "health_resume", "outreach_preview", "outreach_dispatch", "amanda_status", "amanda_preview", "amanda_dispatch", "amanda_schedule", "amanda_self_test", "amanda_limit", "amanda_inbox", "amanda_preferences", "amanda_ai_draft", "amanda_compose_draft", "amanda_batch_draft", "amanda_followup", "amanda_send_index", "amanda_engagement", "amanda_domain_check", "amanda_groups", "amanda_threads", "amanda_reply_preview", "amanda_reply_dispatch"} {
		path := "batches/mail_" + action
		for role, want := range map[string]int{"readonly": http.StatusForbidden, "raw-mcp": http.StatusUnauthorized} {
			if status, _ := u3Request(t, f, path, role, `{}`); status != want {
				t.Fatalf("%s: %s returned %d, expected %d", path, role, status, want)
			}
		}
	}
}

func TestU3HTTPRealJWTAndExactContract(t *testing.T) {
	f := newSourcingOwnerFixture(t)
	for _, role := range []string{"", "readonly", "inactive", "agent", "raw-mcp"} {
		status, body := u3Request(t, f, "strategies/list", role, `{"limit":50,"offset":0}`)
		if status < 400 || strings.Contains(body, `"list"`) {
			t.Fatalf("U3 refused-role boundary: %s status%d", role, status)
		}
	}
	input := sourcingconsole.StrategyCreateArgs{Name: "合成海关导入策略", Config: u3Config(), IdempotencyKey: "u3-http-create-strategy"}
	// Canonical wire arrays are explicit; direct Go nil slices are not a JSON
	// null exception at the public boundary.
	raw := bodyJSON(t, input)
	raw = strings.ReplaceAll(raw, ":null", ":[]")
	status, body := u3Request(t, f, "strategies/create", "admin", raw)
	if status != 200 || !strings.Contains(body, `"success":true`) || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_strategies`) != 1 {
		t.Fatal("U3 owner create failed")
	}
	status, body = u3Request(t, f, "strategies/create", "admin", `{"name":"拒绝别名","config":{"Filters":{}},"idempotency_key":"u3-http-bad-nested"}`)
	if status != 200 || !strings.Contains(body, `"success":false`) || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_strategies`) != 1 {
		t.Fatal("U3 nested contract accepted")
	}
	if f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 {
		t.Fatal("strategy wrote sending contact")
	}
}
