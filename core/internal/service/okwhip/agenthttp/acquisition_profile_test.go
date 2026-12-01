package agenthttp

// Controlled acquisition MCP profile: two dedicated one-day clients hold a
// closed list of the native prospect search, Brave preview, AI and WhatsApp
// acquisition tools, with fixed per-task and per-token limits and explicit
// keyword filters. No send, transfer, discovery storage or approval tool is
// reachable, and the other profiles and existing tokens are unchanged.

import (
	"context"
	"strings"
	"testing"

	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingconsole"
)

func acquisitionScopes() []string {
	available := map[authz.Action]bool{}
	for _, action := range authz.AvailableAgentActions() {
		available[action] = true
	}
	out := []string{}
	for _, action := range authz.AcquisitionMCPActions() {
		if available[action] {
			out = append(out, string(action))
		}
	}
	return out
}

func acquisitionToken(t *testing.T, f *httpFixture, client string) agent.IssuedToken {
	t.Helper()
	token, err := agent.NewStore(f.db).Issue(context.Background(), f.owner, agent.IssueInput{ClientID: client, Scopes: acquisitionScopes(), Confirm: true, IdempotencyKey: "synthetic-issue-" + client})
	if err != nil {
		t.Fatal(err)
	}
	if token.ExpiresAt-token.CreatedAt != 86400 {
		t.Fatal("acquisition token must last exactly one day")
	}
	return token
}

func TestAcquisitionMCPProfileIsClosedBoundedAndRevocable(t *testing.T) {
	f := searchFixture(t, true)
	strategy := seedSearch(t, f)
	for _, flag := range []string{"BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "BILLIONMAIL_OKWHIP_U3_ENABLED"} {
		t.Setenv(flag, "true")
	}
	// Before the opt-in flag no acquisition client can be issued.
	if _, err := agent.NewStore(f.db).Issue(context.Background(), f.owner, agent.IssueInput{ClientID: "codex-acquire", Scopes: []string{string(authz.SourcingSearchStart)}, Confirm: true, IdempotencyKey: "synthetic-issue-early"}); err == nil {
		t.Fatal("acquisition scopes issued without the opt-in flag")
	}
	t.Setenv(authz.AcquisitionMCPEnv, "true")
	token := acquisitionToken(t, f, "codex-acquire")

	// The catalog is the closed list: no send, transfer, discovery, approval or import.
	status, catalog := f.request(t, "GET", CatalogPath, token.Token, nil, nil)
	if status != 200 || len(catalog["tools"].([]any)) != len(acquisitionScopes()) {
		t.Fatal("acquisition catalog", status, catalog)
	}
	for _, item := range catalog["tools"].([]any) {
		name := item.(map[string]any)["name"].(string)
		if !authz.IsAcquisitionMCPAction(authz.Action(name)) {
			t.Fatal("tool outside the closed list", name)
		}
	}
	for _, name := range []string{"sourcing_search_discover", "whatsapp_acquisition_transfer", "suppression_add", "sourcing_companies_approve", "sourcing_import_commit", "whatsapp_drafts_save", "email_draft_create"} {
		if authz.IsAcquisitionMCPAction(authz.Action(name)) {
			t.Fatal("closed list contains", name)
		}
		if status, _ := f.request(t, "POST", CallPath, token.Token, call(name, map[string]any{}), nil); status == 200 {
			t.Fatal("tool reachable outside the profile", name)
		}
	}
	// A scope outside the list cannot be issued to an acquisition client, and
	// an existing client cannot pick up the acquisition-only scopes.
	for _, bad := range []agent.IssueInput{
		{ClientID: "claude-acquire", Scopes: []string{string(authz.SourcingSearchDiscover)}},
		{ClientID: "claude-acquire", Scopes: []string{string(authz.WhatsAppAcquisitionTransfer)}},
		{ClientID: "claude-acquire", Scopes: []string{string(authz.SourcingSearchStart)}, ValidDays: 7},
		{ClientID: "claude-remote", Scopes: []string{string(authz.SourcingSearchStart)}},
	} {
		bad.Confirm, bad.IdempotencyKey = true, "synthetic-issue-bad-"+bad.ClientID
		if _, err := agent.NewStore(f.db).Issue(context.Background(), f.owner, bad); err == nil {
			t.Fatal("issued outside the profile", bad)
		}
	}

	start := func(key string, limit int, keywords ...string) (int, map[string]any) {
		args := sourcingconsole.SearchStartArgs{StrategyID: strategy.ID, StrategyVersion: strategy.Version, Filters: strategy.Config.Filters, Limit: limit, IdempotencyKey: key}
		args.Filters.IncludeAll, args.Filters.IncludeAny = []sourcing.Keyword{}, []sourcing.Keyword{}
		for _, k := range keywords {
			args.Filters.IncludeAll = append(args.Filters.IncludeAll, sourcing.Keyword{Term: k, Match: "exact"})
		}
		return f.request(t, "POST", CallPath, token.Token, call(string(authz.SourcingSearchStart), args), nil)
	}
	// Explicit keyword filter and the per-task row cap are required.
	if status, _ := start("acq-no-keyword-01", 10); status != 400 {
		t.Fatal("search without a keyword filter accepted", status)
	}
	if status, _ := start("acq-blank-keyword", 10, "  "); status != 400 {
		t.Fatal("blank keyword accepted", status)
	}
	if status, _ := start("acq-too-many-rows", AcquisitionRunLimit+1, "cream"); status != 400 {
		t.Fatal("per-task row cap not enforced", status)
	}
	status, first := start("acq-search-000001", 10, "cream")
	if status != 200 || first["result"].(map[string]any)["total"] != float64(2) {
		t.Fatal("bounded keyword search", status, first)
	}
	// Idempotent: the same key returns the same run.
	_, again := start("acq-search-000001", 10, "cream")
	if again["result"].(map[string]any)["run"].(map[string]any)["id"] != first["result"].(map[string]any)["run"].(map[string]any)["id"] {
		t.Fatal("retry created a different run")
	}
	// Brave only, bounded count, keyword query; refused before any provider I/O.
	for _, bad := range []map[string]any{
		{"provider": "hunter", "domain": "x.example.invalid", "count": 1, "request_id": "acq-preview-hunter-1", "confirm": true},
		{"provider": "brave", "query": "cream", "count": AcquisitionPreviewCount + 1, "request_id": "acq-preview-count-1", "confirm": true},
		{"provider": "brave", "query": " ", "count": 1, "request_id": "acq-preview-blank-1", "confirm": true},
	} {
		if status, _ := f.request(t, "POST", CallPath, token.Token, call(string(authz.SourcingSearchPreview), bad), nil); status != 400 {
			t.Fatal("preview outside the profile accepted", bad, status)
		}
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_agent_search_attempts`) != 0 {
		t.Fatal("a refused preview reserved a paid attempt")
	}

	// Per-token hard cap: attempts are counted, refusals included, and the
	// call after the cap is refused with 429 whatever its key.
	for i := 0; ; i++ {
		status, _ := start("acq-cap-"+strings.Repeat("x", 4)+string(rune('a'+i%26))+string(rune('a'+i/26)), 1, "cream")
		used := f.count(t, `SELECT COUNT(*) FROM okwhip_agent_calls WHERE token_id=? AND tool='sourcing_search_start'`, token.ID)
		if used <= AcquisitionMaxSearchRuns && status != 200 {
			t.Fatal("call within the cap refused", used, status)
		}
		if used > AcquisitionMaxSearchRuns {
			if status != 429 {
				t.Fatal("per-token cap not enforced", used, status)
			}
			break
		}
	}
	if n := f.count(t, `SELECT COUNT(*) FROM bm_contacts`); n != 0 {
		t.Fatal("acquisition wrote contacts")
	}

	// Revocation takes effect on the next request.
	if _, err := agent.NewStore(f.db).Revoke(context.Background(), f.owner, agent.RevokeInput{ID: token.ID, Confirm: true, IdempotencyKey: "synthetic-revoke-acq"}); err != nil {
		t.Fatal(err)
	}
	if status, _ := f.request(t, "GET", CatalogPath, token.Token, nil, nil); status != 401 {
		t.Fatal("revoked token still accepted", status)
	}
	// Turning the flag off disables a live token too.
	other := acquisitionToken(t, f, "claude-acquire")
	t.Setenv(authz.AcquisitionMCPEnv, "false")
	if status, _ := f.request(t, "GET", CatalogPath, other.Token, nil, nil); status != 401 {
		t.Fatal("token usable with the opt-in flag off", status)
	}
	// Existing tokens did not gain the profile's tools.
	t.Setenv(authz.AcquisitionMCPEnv, "true")
	if status, _ := f.request(t, "POST", CallPath, f.first.Token, call(string(authz.SourcingSearchPreview), map[string]any{"provider": "brave", "query": "cream", "count": 1, "request_id": "acq-legacy-0000001", "confirm": true}), nil); status == 200 {
		t.Fatal("legacy token reached the preview")
	}
}
