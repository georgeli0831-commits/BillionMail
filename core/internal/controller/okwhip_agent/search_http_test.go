package okwhip_agent_test

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/agenthttp"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingconsole"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSearchHTTPActualJWTAndMCPCrossRead(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_SEARCH_BRAVE_ENABLED", "false")
	t.Setenv("BILLIONMAIL_OKWHIP_SEARCH_BRAVE_API_KEY", "")
	f := newSourcingOwnerFixture(t)
	for _, role := range []string{"", "readonly", "inactive", "agent", "raw-mcp"} {
		status, body := u3Request(t, f, "search/provider_status", role, `{}`)
		if status < 400 || strings.Contains(body, `"provider"`) {
			t.Fatal("search exposed metadata to a non-owner")
		}
	}
	row, err := f.db.GetOne(context.Background(), `SELECT account_id FROM account WHERE username='fixture-admin'`)
	if err != nil {
		t.Fatal(err)
	}
	owner := authz.Principal{Channel: "ui", AccountID: row["account_id"].Int64()}
	actor := sourcing.Actor{ID: owner.AccountID, Label: "ui:synthetic", Source: "ui", Owner: true, IdempotencyKey: "http-search-strategy"}
	data := sourcing.NewStore(f.db)
	strategy, err := data.CreateStrategy(context.Background(), "合成关键词找客", u3Config(), actor)
	if err != nil {
		t.Fatal(err)
	}
	actor.IdempotencyKey = "http-search-company"
	if _, err = data.CreateCompany(context.Background(), strategy.ID, 1, sourcing.CompanyInput{Name: "Synthetic cream distributor", Country: "US", EntityRole: "buyer", CompanyType: "distributor_wholesale"}, actor); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_MCP_ENABLED", "true")
	issued, err := f.store.Issue(context.Background(), owner, agent.IssueInput{ClientID: "search-http-cross-read", Scopes: []string{string(authz.SourcingSearchStart), string(authz.SourcingSearchGet)}, Confirm: true, IdempotencyKey: "http-search-issue"})
	if err != nil {
		t.Fatal(err)
	}
	mcp := httptest.NewUnstartedServer(nil)
	mcp.Config.Handler = agenthttp.Handler(f.db, mcp.Listener.Addr().String())
	mcp.Start()
	t.Cleanup(mcp.Close)
	args := sourcingconsole.SearchStartArgs{StrategyID: strategy.ID, StrategyVersion: 1, Filters: strategy.Config.Filters, Limit: 50, IdempotencyKey: "http-search-mcp-start"}
	raw := strings.ReplaceAll(bodyJSON(t, map[string]any{"tool": string(authz.SourcingSearchStart), "arguments": args}), ":null", ":[]")
	req, _ := http.NewRequest("POST", mcp.URL+agenthttp.CallPath, strings.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+issued.Token)
	req.Header.Set("Content-Type", "application/json")
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal("synthetic MCP transport failed")
	}
	defer response.Body.Close()
	var reply struct {
		Result sourcingsearch.Page `json:"result"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&reply) != nil || response.StatusCode != 200 || reply.Result.Run.ID == "" || reply.Result.Total != 1 {
		t.Fatal("MCP did not create actual search run")
	}
	status, body := u3Request(t, f, "search/get", "admin", bodyJSON(t, sourcingconsole.SearchGetArgs{RunID: reply.Result.Run.ID}))
	var output struct {
		Success bool               `json:"success"`
		Data    sourcingsearch.Run `json:"data"`
	}
	if status != 200 || json.Unmarshal([]byte(body), &output) != nil || !output.Success || output.Data.ID != reply.Result.Run.ID || output.Data.Counts.Scanned != 1 {
		t.Fatal("actual JWT UI could not read MCP-created run")
	}
	status, body = u3Request(t, f, "search/provider_status", "admin", `{}`)
	if status != 200 || !strings.Contains(body, `"status":"not_configured"`) || strings.Contains(body, "api_key") {
		t.Fatal("UI provider metadata was misleading")
	}
	status, body = u3Request(t, f, "search/get", "admin", `{"Run_id":"bad"}`)
	if status != 200 || !strings.Contains(body, `"success":false`) || strings.Contains(body, `"id":"`) {
		t.Fatal("UI accepted alias argument")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED", "false")
	status, _ = u3Request(t, f, "search/provider_status", "admin", `{}`)
	if status != 404 {
		t.Fatal("bound controller did not immediately honor disabled flag")
	}
	if f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_search_runs`) != 1 {
		t.Fatal("UI search created contacts or duplicate runs")
	}
}
