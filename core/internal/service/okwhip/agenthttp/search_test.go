package agenthttp

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingconsole"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/gogf/gf/v2/database/gdb"
)

func searchFixture(t *testing.T, enabled bool) *httpFixture {
	t.Helper()
	t.Setenv("BILLIONMAIL_OKWHIP_SEARCH_BRAVE_ENABLED", "false")
	t.Setenv("BILLIONMAIL_OKWHIP_SEARCH_BRAVE_API_KEY", "")
	t.Setenv("BILLIONMAIL_OKWHIP_SEARCH_BRAVE_STORAGE_RIGHTS_CONFIRMED", "false")
	if enabled {
		t.Setenv("BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED", "true")
	} else {
		t.Setenv("BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED", "false")
	}
	f := sourcingFixture(t)
	for _, statement := range append(sourcingsearch.SchemaStatements(), sourcingsearch.DiscoverySchemaStatements()...) {
		f.exec(t, statement)
	}
	return f
}

func seedSearch(t *testing.T, f *httpFixture) sourcing.Strategy {
	t.Helper()
	ctx := context.Background()
	store := sourcing.NewStore(f.db)
	actor := sourcing.Actor{ID: f.owner.AccountID, Label: "ui:synthetic", Source: "ui", Owner: true, IdempotencyKey: "search-seed-strategy"}
	config := sourcingConfig()
	config.AllowedSources = append(config.AllowedSources, "web")
	strategy, err := store.CreateStrategy(ctx, "Synthetic searchable pool", config, actor)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Cream Bakery One", "Cream Bakery Two"} {
		actor.IdempotencyKey = "search-seed-" + name
		_, err := store.CreateCompany(ctx, strategy.ID, strategy.Version, sourcing.CompanyInput{Name: name, Domain: "bakery.example.invalid", Country: "US", EntityRole: "buyer", CompanyType: "distributor_wholesale"}, actor)
		if err != nil {
			t.Fatal(err)
		}
	}
	return strategy
}

func TestU3SearchMCPAndUIShareSnapshot(t *testing.T) {
	f := searchFixture(t, true)
	strategy := seedSearch(t, f)
	status, catalog := f.request(t, "GET", CatalogPath, f.first.Token, nil, nil)
	if status != 200 || len(catalog["tools"].([]any)) != 18+len(authz.SearchAgentActions()) {
		t.Fatal("search tools absent from scoped catalog")
	}
	args := sourcingconsole.SearchStartArgs{StrategyID: strategy.ID, StrategyVersion: strategy.Version, Filters: strategy.Config.Filters, Limit: 1, IdempotencyKey: "mcp-search-snapshot"}
	args.Filters.IncludeAll = []sourcing.Keyword{{Term: "cream", Match: "exact"}}
	page := f.sourcingCall(t, string(authz.SourcingSearchStart), args)
	run := page["run"].(map[string]any)
	id := run["id"].(string)
	if page["total"] != float64(2) || len(page["hits"].([]any)) != 1 || page["next_cursor"] == "" || run["filters_overridden"] != true {
		t.Fatal("search did not create a bounded explainable snapshot")
	}
	raw, _ := json.Marshal(sourcingconsole.SearchGetArgs{RunID: id})
	result, write, err := sourcingconsole.Execute(context.Background(), f.db, f.owner, authz.SourcingSearchGet, raw, nil)
	if err != nil || write || result.(sourcingsearch.Run).ID != id {
		t.Fatal("owner adapter could not read MCP run", err)
	}
	second := f.sourcingCall(t, string(authz.SourcingSearchResults), sourcingconsole.SearchResultsArgs{RunID: id, Cursor: page["next_cursor"].(string), Limit: 1})
	if len(second["hits"].([]any)) != 1 || second["next_cursor"] != "" {
		t.Fatal("signed cursor did not return second page")
	}
	if again := f.sourcingCall(t, string(authz.SourcingSearchStart), args); again["run"].(map[string]any)["id"] != id {
		t.Fatal("retry created a different run")
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_search_runs`) != 1 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_search_audit`) != 1 || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_calls WHERE tool='sourcing_search_start' AND status='success'`) != 2 || f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 {
		t.Fatal("search idempotency, audit or no-contact invariant failed")
	}
	provider := f.sourcingCall(t, string(authz.SourcingSearchProviderStatus), map[string]any{})
	encoded, _ := json.Marshal(provider)
	if provider["status"] != "not_configured" || strings.Contains(string(encoded), "api_key") {
		t.Fatal("unconfigured provider was misrepresented or exposed configuration")
	}
	for _, bad := range []sourcingconsole.SearchResultsArgs{{RunID: id, Cursor: page["next_cursor"].(string) + "x", Limit: 1}, {RunID: id, Limit: 51}} {
		status, body := f.request(t, "POST", CallPath, f.first.Token, call(string(authz.SourcingSearchResults), bad), nil)
		if status != 400 || body["result"] != nil {
			t.Fatal("invalid cursor or limit accepted")
		}
	}
	args.Filters.Countries = []string{"CA"}
	status, body := f.request(t, "POST", CallPath, f.first.Token, call(string(authz.SourcingSearchStart), args), nil)
	if status != 409 || body["error"].(map[string]any)["code"] != "CONFLICT" {
		t.Fatal("same-key different-filter conflict lost in MCP adapter")
	}
}

func TestU3SearchMCPAuditFailureAndLiveScopeRevocation(t *testing.T) {
	f := searchFixture(t, true)
	strategy := seedSearch(t, f)
	identity, err := agent.NewStore(f.db).Authenticate(context.Background(), f.first.Token)
	if err != nil {
		t.Fatal(err)
	}
	args := sourcingconsole.SearchStartArgs{StrategyID: strategy.ID, StrategyVersion: 1, Filters: strategy.Config.Filters, Limit: 50, IdempotencyKey: "search-audit-rollback"}
	raw, _ := json.Marshal(args)
	_, _, err = sourcingconsole.Execute(context.Background(), f.db, identity.Principal, authz.SourcingSearchStart, raw, func(context.Context, gdb.TX, any) error { return errors.New("synthetic completion failure") })
	if err == nil || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_search_runs`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_search_hits`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_search_audit`) != 0 {
		t.Fatal("failed MCP completion audit committed search snapshot")
	}
	if _, _, err = sourcingconsole.Execute(context.Background(), f.db, identity.Principal, authz.SourcingSearchStart, raw, nil); !errors.Is(err, authz.ErrActionDenied) {
		t.Fatal("MCP mutation allowed without atomic completion")
	}
	for _, invalid := range []string{`{"strategy_id":1,"filters":{"Schema_version":1}}`, `{"run_id":null}`, `{"run_id":"a","run_id":"b"}`} {
		action := authz.SourcingSearchGet
		if strings.Contains(invalid, "strategy_id") {
			action = authz.SourcingSearchStart
		}
		status, _ := f.request(t, "POST", CallPath, f.first.Token, call(string(action), json.RawMessage(invalid)), nil)
		if status != 400 {
			t.Fatal("strict nested search arguments bypassed adapter")
		}
	}
	f.exec(t, `UPDATE okwhip_agent_tokens SET scopes='["suppression_check"]'::jsonb WHERE id=?`, f.first.ID)
	if _, _, err = sourcingconsole.Execute(context.Background(), f.db, identity.Principal, authz.SourcingSearchStart, raw, func(context.Context, gdb.TX, any) error { return nil }); !errors.Is(err, authz.ErrActionDenied) {
		t.Fatal("cached principal bypassed live scope removal")
	}
	f.exec(t, `UPDATE account SET status=0 WHERE account_id=?`, f.second.AccountID)
	status, _ := f.request(t, "POST", CallPath, f.second.Token, call(string(authz.SourcingSearchProviderStatus), map[string]any{}), nil)
	if status != 401 {
		t.Fatal("inactive agent retained search access")
	}
}

func TestU3SearchOldTokensGainNoScopeAndSwitchOffIsImmediate(t *testing.T) {
	f := searchFixture(t, false)
	if len(f.first.Scopes) != 18 {
		t.Fatal("fixture does not represent a pre-search token")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED", "true")
	status, body := f.request(t, "GET", CatalogPath, f.first.Token, nil, nil)
	if status != 200 || len(body["tools"].([]any)) != 18 {
		t.Fatal("old token gained newly introduced scopes")
	}
	status, _ = f.request(t, "POST", CallPath, f.first.Token, call(string(authz.SourcingSearchProviderStatus), map[string]any{}), nil)
	if status != 403 {
		t.Fatal("old token acquired search action")
	}
	f.first = f.issue(t, "search-opt-in")
	if len(f.first.Scopes) != 18+len(authz.SearchAgentActions()) {
		t.Fatal("explicit search scopes not issued")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED", "false")
	status, _ = f.request(t, "POST", CallPath, f.first.Token, call(string(authz.SourcingSearchProviderStatus), map[string]any{}), nil)
	if status != 403 {
		t.Fatal("search disable did not take effect immediately")
	}
}
