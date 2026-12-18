package okwhip_agent_test

import (
	controller "billionmail-core/internal/controller/okwhip_whatsapp"
	"billionmail-core/internal/service/middlewares"
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/agenthttp"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/routes"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"billionmail-core/internal/service/okwhip/whatsappconsole"
	"billionmail-core/internal/service/rbac"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/os/gsession"
)

type whatsappHTTPFixture struct {
	owner     *ownerFixture
	client    agent.IssuedToken
	companyID int64
	mcp       string
}

func newWhatsAppHTTPFixture(t *testing.T) whatsappHTTPFixture {
	t.Helper()
	t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_W1_ENABLED", "false")
	f := newOwnerFixture(t, false)
	f.exec(t, `CREATE TABLE bm_contact_groups(id BIGINT PRIMARY KEY,name TEXT)`)
	f.exec(t, `INSERT INTO bm_contact_groups VALUES(1,'Synthetic foodservice')`)
	f.exec(t, `CREATE TABLE bm_contacts(id BIGSERIAL PRIMARY KEY,email TEXT,group_id BIGINT,active INT,status INT,create_time BIGINT,UNIQUE(group_id,email))`)
	for _, statement := range append(sourcing.SchemaStatements(), whatsapp.SchemaStatements()...) {
		f.exec(t, statement)
	}
	ctx := context.Background()
	row, err := f.db.GetOne(ctx, `SELECT account_id FROM account WHERE username='fixture-admin'`)
	if err != nil {
		t.Fatal(err)
	}
	owner := authz.Principal{Channel: "ui", AccountID: row["account_id"].Int64()}
	actor := sourcing.Actor{ID: owner.AccountID, Label: "ui:synthetic", Source: "ui", Owner: true, IdempotencyKey: "wa-jwt-strategy"}
	store := sourcing.NewStore(f.db)
	strategy, err := store.CreateStrategy(ctx, "Synthetic WhatsApp workspace", u3Config(), actor)
	if err != nil {
		t.Fatal(err)
	}
	actor.IdempotencyKey = "wa-jwt-company"
	company, err := store.CreateCompany(ctx, strategy.ID, 1, sourcing.CompanyInput{Name: "Synthetic Bakery", EntityRole: "buyer", CompanyType: "bakery"}, actor)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_W1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_MCP_ENABLED", "true")
	scopes := []string{}
	for _, action := range authz.WhatsAppAgentActions() {
		scopes = append(scopes, string(action))
	}
	issued, err := f.store.Issue(ctx, owner, agent.IssueInput{ClientID: "wa-jwt-explicit", Scopes: scopes, Confirm: true, IdempotencyKey: "wa-jwt-token-issue"})
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := authz.FromControllers(routes.Controllers()...)
	if err != nil {
		t.Fatal(err)
	}
	signing := &rbac.JWTService{Secret: "synthetic-um-owner-http-signing-key", AccessExpiry: time.Hour}
	server := g.Server(fmt.Sprintf("wa-owner-http-%d", time.Now().UnixNano()))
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
		t.Fatal("WhatsApp JWT listener failed")
	}
	t.Cleanup(func() { _ = server.Shutdown() })
	f.origin = fmt.Sprintf("http://127.0.0.1:%d", server.GetListenedPort())
	mcp := httptest.NewUnstartedServer(nil)
	mcp.Config.Handler = agenthttp.Handler(f.db, mcp.Listener.Addr().String())
	mcp.Start()
	t.Cleanup(mcp.Close)
	return whatsappHTTPFixture{f, issued, company.Company.ID, mcp.URL}
}

func whatsappWire(t *testing.T, url, token string, body any) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest("POST", url, strings.NewReader(bodyJSON(t, body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	reply, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal("WhatsApp synthetic transport failed")
	}
	defer reply.Body.Close()
	var result map[string]any
	if strings.Contains(reply.Header.Get("Content-Type"), "application/json") {
		if json.NewDecoder(io.LimitReader(reply.Body, 1<<20)).Decode(&result) != nil {
			t.Fatal("WhatsApp safe response invalid")
		}
	}
	return reply.StatusCode, result
}

func (f whatsappHTTPFixture) ui(t *testing.T, action, role string, body any) (int, map[string]any) {
	return whatsappWire(t, f.owner.origin+"/api/okwhip/v1/whatsapp/"+action, f.owner.apiJWT(t, role), body)
}
func (f whatsappHTTPFixture) mcpCall(t *testing.T, action authz.Action, body any) map[string]any {
	t.Helper()
	status, reply := whatsappWire(t, f.mcp+agenthttp.CallPath, f.client.Token, map[string]any{"tool": string(action), "arguments": body})
	if status != 200 {
		t.Fatalf("WhatsApp scoped tool failed safely: %s status=%d", action, status)
	}
	return reply["result"].(map[string]any)
}

func TestWhatsAppHTTPRealJWTAndMCPShareManualWorkspace(t *testing.T) {
	f := newWhatsAppHTTPFixture(t)
	for _, role := range []string{"", "readonly", "inactive", "agent", "raw-mcp"} {
		status, body := f.ui(t, "metadata", role, map[string]any{})
		if status < 400 || body["data"] != nil {
			t.Fatal("WhatsApp metadata exposed to non-owner", role)
		}
	}
	status, metadata := f.ui(t, "metadata", "admin", map[string]any{})
	if status != 200 || metadata["data"].(map[string]any)["connection_status"] != "not_configured" || metadata["data"].(map[string]any)["can_send"] != false || metadata["data"].(map[string]any)["official_window_status"] != "unknown" {
		t.Fatal("WhatsApp metadata implied connection/send/window")
	}
	status, _ = whatsappWire(t, f.mcp+agenthttp.CallPath, f.owner.bootstrap.Token, map[string]any{"tool": string(authz.WhatsAppMetadata), "arguments": map[string]any{}})
	if status != 403 {
		t.Fatal("old token acquired WhatsApp scope")
	}
	create := whatsappconsole.CreateArgs{Identity: whatsapp.IdentityInput{CompanyID: f.companyID, AccountRef: "synthetic-business", UserID: "synthetic-user", DisplayName: "Synthetic buyer"}, IdempotencyKey: "wa-jwt-owner-create"}
	status, created := f.ui(t, "identities/create", "admin", create)
	if status != 200 || created["success"] != true {
		t.Fatal("JWT owner failed to create manual identity")
	}
	identity := created["data"].(map[string]any)["identity"].(map[string]any)
	id := int64(identity["id"].(float64))
	detail := f.mcpCall(t, authz.WhatsAppIdentitiesGet, whatsappconsole.IDArgs{ID: id})
	if detail["identity"].(map[string]any)["version"] != float64(1) || detail["company"].(map[string]any)["id"] != float64(f.companyID) {
		t.Fatal("MCP did not read JWT-created identity/current company")
	}
	draft := whatsappconsole.DraftArgs{ID: id, Version: 1, Draft: whatsapp.DraftInput{Kind: "text", Purpose: "service", Text: "Synthetic service reply"}, IdempotencyKey: "wa-jwt-service-draft"}
	f.mcpCall(t, authz.WhatsAppDraftsSave, draft)
	f.mcpCall(t, authz.WhatsAppDraftsSave, draft)
	claimed := time.Now().Add(-time.Hour).Unix()
	f.mcpCall(t, authz.WhatsAppNotesAdd, whatsappconsole.NoteArgs{ID: id, Version: 2, Note: whatsapp.NoteInput{Direction: "inbound", Text: "Synthetic manually recorded inbound", OccurredAt: claimed}, IdempotencyKey: "wa-jwt-manual-note"})
	task := f.mcpCall(t, authz.WhatsAppTasksSave, whatsappconsole.TaskArgs{ID: id, Version: 3, Task: whatsapp.TaskInput{Title: "Synthetic internal follow-up"}, IdempotencyKey: "wa-jwt-save-task"})
	f.mcpCall(t, authz.WhatsAppTasksComplete, whatsappconsole.CompleteArgs{ID: id, Version: 4, TaskID: int64(task["related_id"].(float64)), TaskVersion: 1, IdempotencyKey: "wa-jwt-complete-task"})
	for _, bad := range []struct {
		action authz.Action
		input  any
	}{
		{authz.WhatsAppIdentitiesConsent, whatsappconsole.ConsentArgs{ID: id, Version: 5, Consent: whatsapp.ConsentInput{Status: "opted_in", Source: "Synthetic owner claim", At: time.Now().Unix()}, IdempotencyKey: "wa-jwt-no-agent-optin"}},
		{authz.WhatsAppIdentitiesUpdate, whatsappconsole.ProfileArgs{ID: id, Version: 5, Profile: whatsapp.ProfileInput{CompanyID: f.companyID, DisplayName: "No agent profile"}, IdempotencyKey: "wa-jwt-no-agent-profile"}},
		{authz.WhatsAppDraftsSave, whatsappconsole.DraftArgs{ID: id, Version: 5, Draft: whatsapp.DraftInput{Kind: "text", Purpose: "marketing", Text: "Synthetic marketing"}, IdempotencyKey: "wa-jwt-no-marketing"}},
		{authz.Action("whatsapp_send"), map[string]any{"id": id}},
		{authz.Action("whatsapp_identities_unblock"), map[string]any{"id": id}},
	} {
		status, reply := whatsappWire(t, f.mcp+agenthttp.CallPath, f.client.Token, map[string]any{"tool": string(bad.action), "arguments": bad.input})
		if status < 400 || reply["result"] != nil {
			t.Fatal("MCP gained forbidden WhatsApp capability", bad.action)
		}
	}
	f.mcpCall(t, authz.WhatsAppIdentitiesConsent, whatsappconsole.ConsentArgs{ID: id, Version: 5, Consent: whatsapp.ConsentInput{Status: "opted_out", Source: "Synthetic explicit exit", At: time.Now().Unix()}, IdempotencyKey: "wa-jwt-agent-optout"})
	f.mcpCall(t, authz.WhatsAppIdentitiesBlock, whatsappconsole.BlockArgs{ID: id, Version: 6, Reason: "Synthetic do not contact", IdempotencyKey: "wa-jwt-agent-block"})
	draft.Version, draft.IdempotencyKey = 7, "wa-jwt-blocked-draft"
	status, reply := whatsappWire(t, f.mcp+agenthttp.CallPath, f.client.Token, map[string]any{"tool": string(authz.WhatsAppDraftsSave), "arguments": draft})
	if status < 400 || reply["result"] != nil {
		t.Fatal("opted-out/blocked identity prepared draft")
	}
	f.mcpCall(t, authz.WhatsAppNotesAdd, whatsappconsole.NoteArgs{ID: id, Version: 7, Note: whatsapp.NoteInput{Direction: "note", Text: "Synthetic historical note after exit"}, IdempotencyKey: "wa-jwt-history-after-exit"})
	status, reply = f.ui(t, "identities/get", "admin", whatsappconsole.IDArgs{ID: id})
	if status != 200 || reply["success"] != true {
		t.Fatal("JWT owner could not read MCP writes")
	}
	data := reply["data"].(map[string]any)
	identity = data["identity"].(map[string]any)
	if identity["version"] != float64(8) || identity["consent_status"] != "opted_out" || identity["blocked"] != true || identity["draft_allowed"] != false || identity["official_window_status"] != "unknown" || identity["last_official_inbound_at"] != float64(0) || identity["official_window_expires_at"] != float64(0) {
		t.Fatal("UI did not reflect shared versions, exit, block or unknown provider window")
	}
	if data["timeline"].(map[string]any)["total"] != float64(8) || data["drafts"].(map[string]any)["total"] != float64(1) || data["tasks"].(map[string]any)["list"].([]any)[0].(map[string]any)["status"] != "done" {
		t.Fatal("UI timeline/draft/task persistence mismatched")
	}
	for _, item := range data["timeline"].(map[string]any)["list"].([]any) {
		event := item.(map[string]any)
		if event["source"] != "manual" || event["created_at"].(float64) <= 0 {
			t.Fatal("manual history represented as provider receipt")
		}
	}
	if f.owner.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 || f.owner.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_audit`) != 8 {
		t.Fatal("WhatsApp wrote sending contacts or duplicated idempotent audit")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_W1_ENABLED", "false")
	status, _ = f.ui(t, "metadata", "admin", map[string]any{})
	if status != 404 {
		t.Fatal("WhatsApp disabled flag did not take effect on bound route")
	}
}
