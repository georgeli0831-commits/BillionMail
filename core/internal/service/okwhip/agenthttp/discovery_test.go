package agenthttp

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcingconsole"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/gogf/gf/v2/database/gdb"
)

func TestDiscoveryMCPQueueAndStorageRightsGate(t *testing.T) {
	f := searchFixture(t, true)
	strategy := seedSearch(t, f)
	t.Setenv("BILLIONMAIL_OKWHIP_SEARCH_BRAVE_ENABLED", "false")
	t.Setenv("BILLIONMAIL_OKWHIP_SEARCH_BRAVE_API_KEY", "")
	t.Setenv("BILLIONMAIL_OKWHIP_SEARCH_BRAVE_STORAGE_RIGHTS_CONFIRMED", "false")
	args := sourcingconsole.SearchDiscoverArgs{Input: sourcingsearch.DiscoveryInput{StrategyID: strategy.ID, StrategyVersion: 1, Filters: strategy.Config.Filters, Query: "synthetic foodservice", Count: 2, SearchLang: "en", UILang: "en-US"}, IdempotencyKey: "mcp-discovery-queued"}
	refused := func(expected string) {
		t.Helper()
		status, body := f.request(t, "POST", CallPath, f.first.Token, call(string(authz.SourcingSearchDiscover), args), nil)
		if status != 503 || body["error"].(map[string]any)["code"] != expected || body["result"] != nil || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_discovery_runs`) != 0 {
			t.Fatal("provider gate persisted work or lost explicit reason")
		}
	}
	refused("NOT_CONFIGURED")
	t.Setenv("BILLIONMAIL_OKWHIP_SEARCH_BRAVE_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_SEARCH_BRAVE_API_KEY", "synthetic-unused-provider-key")
	refused("STORAGE_RIGHTS_REQUIRED")
	t.Setenv("BILLIONMAIL_OKWHIP_SEARCH_BRAVE_STORAGE_RIGHTS_CONFIRMED", "true")
	// No runtime is started. This test only reserves synthetic queue work and
	// cannot call the real search endpoint, a model, or the mail engine.
	run := f.sourcingCall(t, string(authz.SourcingSearchDiscover), args)
	id := run["id"].(string)
	if run["status"] != "queued" || run["requests_reserved"] != float64(1) || run["requests_used"] != float64(0) || len(run["results"].([]any)) != 0 {
		t.Fatal("queue reservation pretended that external search completed")
	}
	if f.sourcingCall(t, string(authz.SourcingSearchDiscover), args)["id"] != id || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_discovery_runs`) != 1 || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_calls WHERE tool='sourcing_search_discover' AND status='success'`) != 2 {
		t.Fatal("queued discovery was not idempotent and atomically audited")
	}
	raw, _ := json.Marshal(sourcingconsole.SearchGetArgs{RunID: id})
	result, _, err := sourcingconsole.Execute(context.Background(), f.db, f.owner, authz.SourcingSearchDiscoveryGet, raw, nil)
	if err != nil || result.(sourcingsearch.DiscoveryRun).ID != id {
		t.Fatal("UI could not cross-read MCP discovery reservation")
	}
	identity, err := agent.NewStore(f.db).Authenticate(context.Background(), f.first.Token)
	if err != nil {
		t.Fatal(err)
	}
	args.IdempotencyKey = "mcp-discovery-rollback"
	raw, _ = json.Marshal(args)
	_, _, err = sourcingconsole.Execute(context.Background(), f.db, identity.Principal, authz.SourcingSearchDiscover, raw, func(context.Context, gdb.TX, any) error { return errors.New("synthetic atomic audit failure") })
	if err == nil || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_discovery_runs`) != 1 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_discovery_audit`) != 1 {
		t.Fatal("failed completion audit committed discovery reservation")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_SEARCH_BRAVE_STORAGE_RIGHTS_CONFIRMED", "false")
	status, body := f.request(t, "POST", CallPath, f.first.Token, call(string(authz.SourcingSearchDiscoveryGet), sourcingconsole.SearchGetArgs{RunID: id}), nil)
	if status != 503 || body["error"].(map[string]any)["code"] != "STORAGE_RIGHTS_REQUIRED" || body["result"] != nil {
		t.Fatal("historical discovery bypassed withdrawn storage rights")
	}
}
