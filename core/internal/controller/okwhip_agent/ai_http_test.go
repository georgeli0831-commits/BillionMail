package okwhip_agent_test

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/agenthttp"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingai"
	"billionmail-core/internal/service/okwhip/sourcingconsole"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func aiMCPRequest(t *testing.T, origin, token, action string, args any) (int, map[string]any) {
	t.Helper()
	raw := strings.ReplaceAll(bodyJSON(t, map[string]any{"tool": action, "arguments": args}), ":null", ":[]")
	req, _ := http.NewRequest("POST", origin+agenthttp.CallPath, strings.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	reply, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal("AI synthetic MCP transport failed")
	}
	defer reply.Body.Close()
	var result map[string]any
	if json.NewDecoder(io.LimitReader(reply.Body, 1<<20)).Decode(&result) != nil {
		t.Fatal("AI invalid safe response")
	}
	return reply.StatusCode, result
}

func TestAIHTTPRealJWTAndScopedMCPCrossRead(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_U5_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_U5_RESEARCH_ENABLED", "false")
	f := newSourcingOwnerFixture(t)
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	temporary := filepath.Join(t.TempDir(), "core")
	if os.Mkdir(temporary, 0700) != nil || os.Chdir(temporary) != nil {
		t.Fatal("temporary settings context unavailable")
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
	for _, role := range []string{"", "readonly", "inactive", "agent", "raw-mcp"} {
		status, body := u3Request(t, f, "ai/metadata", role, `{}`)
		if status < 400 || strings.Contains(body, `"configured"`) {
			t.Fatal("AI metadata exposed to non-owner", role, status)
		}
	}
	ctx := context.Background()
	row, err := f.db.GetOne(ctx, `SELECT account_id FROM account WHERE username='fixture-admin'`)
	if err != nil {
		t.Fatal(err)
	}
	owner := authz.Principal{Channel: "ui", AccountID: row["account_id"].Int64()}
	actor := sourcing.Actor{ID: owner.AccountID, Label: "ui:synthetic", Source: "ui", Owner: true, IdempotencyKey: "ai-jwt-strategy"}
	store := sourcing.NewStore(f.db)
	strategy, err := store.CreateStrategy(ctx, "Synthetic AI JWT", u3Config(), actor)
	if err != nil {
		t.Fatal(err)
	}
	actor.IdempotencyKey = "ai-jwt-company"
	company, err := store.CreateCompany(ctx, strategy.ID, 1, sourcing.CompanyInput{Name: "Synthetic Bakery", EntityRole: "buyer", CompanyType: "bakery"}, actor)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_MCP_ENABLED", "true")
	scopes := []string{}
	for _, action := range authz.AIAgentActions() {
		scopes = append(scopes, string(action))
	}
	first, err := f.store.Issue(ctx, owner, agent.IssueInput{ClientID: "ai-jwt-client-one", Scopes: scopes, Confirm: true, IdempotencyKey: "ai-jwt-token-one"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.store.Issue(ctx, owner, agent.IssueInput{ClientID: "ai-jwt-client-two", Scopes: scopes, Confirm: true, IdempotencyKey: "ai-jwt-token-two"})
	if err != nil {
		t.Fatal(err)
	}
	mcp := httptest.NewUnstartedServer(nil)
	mcp.Config.Handler = agenthttp.Handler(f.db, mcp.Listener.Addr().String())
	mcp.Start()
	t.Cleanup(mcp.Close)
	args := sourcingconsole.AIStartArgs{Input: sourcingai.StartInput{StrategyID: strategy.ID, StrategyVersion: 1, CompanyIDs: []int64{company.Company.ID}, Filters: strategy.Config.Filters, Mode: "screen", URLs: []sourcingai.CompanyURLs{}}, IdempotencyKey: "ai-jwt-mcp-start"}
	status, reply := aiMCPRequest(t, mcp.URL, first.Token, string(authz.SourcingAIStart), args)
	if status != 200 || reply["result"].(map[string]any)["execution_mode"] != "rules_only" {
		t.Fatal("scoped MCP failed to queue local screen")
	}
	id := reply["result"].(map[string]any)["id"].(string)
	for _, action := range []string{"get", "result"} {
		status, body := u3Request(t, f, "ai/"+action, "admin", bodyJSON(t, sourcingconsole.SearchGetArgs{RunID: id}))
		if status != 200 || !strings.Contains(body, `"success":true`) || !strings.Contains(body, id) {
			t.Fatal("real JWT owner failed to read MCP task", action)
		}
	}
	status, _ = aiMCPRequest(t, mcp.URL, first.Token, string(authz.SourcingAIGet), sourcingconsole.SearchGetArgs{RunID: id})
	if status != 200 {
		t.Fatal("origin client lost own task")
	}
	status, reply = aiMCPRequest(t, mcp.URL, second.Token, string(authz.SourcingAIGet), sourcingconsole.SearchGetArgs{RunID: id})
	if status != 400 || reply["result"] != nil {
		t.Fatal("other MCP client read private task")
	}
	status, body := u3Request(t, f, "ai/metadata", "admin", `{}`)
	if status != 200 || !strings.Contains(body, `"status":"not_configured"`) || strings.Contains(body, "api_key") {
		t.Fatal("AI metadata leaked model configuration or implied readiness")
	}
	status, body = u3Request(t, f, "ai/get", "admin", `{"Run_id":"bad"}`)
	if status != 200 || !strings.Contains(body, `"success":false`) {
		t.Fatal("UI AI accepted alias")
	}
	status, body = u3Request(t, f, "ai/cancel", "admin", bodyJSON(t, sourcingconsole.AICancelArgs{RunID: id, Version: 1, IdempotencyKey: "ai-jwt-owner-cancel"}))
	if status != 200 || !strings.Contains(body, `"status":"cancelled"`) {
		t.Fatal("owner cancellation did not persist")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U5_ENABLED", "false")
	status, _ = u3Request(t, f, "ai/metadata", "admin", `{}`)
	if status != 404 {
		t.Fatal("bound AI controller ignored live disabled flag")
	}
	if f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_runs`) != 1 {
		t.Fatal("AI adapter wrote contacts or duplicate task")
	}
}
