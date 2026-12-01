package agenthttp

// Controlled acquisition MCP profile: two dedicated one-day clients hold a
// closed list of the native prospect search, Brave preview, AI and WhatsApp
// acquisition tools, with fixed per-task and per-token limits and explicit
// keyword filters. No send, transfer, discovery storage or approval tool is
// reachable, and the other profiles and existing tokens are unchanged.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingai"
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

// Review of 2b127ec: URLs are grouped per company (up to 3 each), so capping
// len(Input.URLs) let 10 companies × 3 = 30 URLs through a 10-URL promise.
// The total is now counted and refused first.
func TestAcquisitionAIURLCapCountsEveryURL(t *testing.T) {
	urls := func(companies, each int) []sourcingai.CompanyURLs {
		out := []sourcingai.CompanyURLs{}
		for c := 0; c < companies; c++ {
			item := sourcingai.CompanyURLs{CompanyID: int64(c + 1)}
			for u := 0; u < each; u++ {
				item.URLs = append(item.URLs, fmt.Sprintf("https://c%d.example.invalid/%d", c, u))
			}
			out = append(out, item)
		}
		return out
	}
	args := func(list []sourcingai.CompanyURLs) json.RawMessage {
		ids := []int64{}
		for _, item := range list {
			ids = append(ids, item.CompanyID)
		}
		a := sourcingconsole.AIStartArgs{Input: sourcingai.StartInput{StrategyID: 1, StrategyVersion: 1, CompanyIDs: ids, Mode: "research", URLs: list,
			Filters: sourcing.Filters{IncludeAll: []sourcing.Keyword{{Term: "cream", Match: "exact"}}}}, IdempotencyKey: "acq-ai-urls-0001"}
		raw, _ := json.Marshal(a)
		return raw
	}
	for _, c := range []struct {
		name      string
		list      []sourcingai.CompanyURLs
		permitted bool
	}{
		{"10 companies × 3 URLs", urls(10, 3), false},
		{"4 companies × 3 URLs", urls(4, 3), false},
		{"11 companies × 0 URLs", urls(11, 0), false},
		{"10 companies × 1 URL", urls(10, 1), true},
		{"3 × 3 + 1 × 1 = 10 URLs", append(urls(3, 3), sourcingai.CompanyURLs{CompanyID: 4, URLs: []string{"https://d.example.invalid/"}}), true},
		{"no URLs", urls(0, 0), true},
	} {
		err := validAcquisitionArgs(authz.SourcingAIStart, args(c.list))
		if (err == nil) != c.permitted {
			t.Fatalf("%s: permitted=%v err=%v", c.name, c.permitted, err)
		}
	}
}

func TestAcquisitionAIURLCapOverHTTP(t *testing.T) {
	f := aiHTTPFixture(t, true)
	start := seedAIHTTP(t, f)
	t.Setenv(authz.AcquisitionMCPEnv, "true")
	token := acquisitionToken(t, f, "claude-acquire")
	// 10 companies × 3 URLs: refused before any run, audit row or model call.
	over := start
	over.Input.Mode, over.IdempotencyKey = "research", "acq-ai-over-urls-1"
	over.Input.Filters.IncludeAll = []sourcing.Keyword{{Term: "bakery", Match: "exact"}}
	over.Input.URLs = []sourcingai.CompanyURLs{}
	over.Input.CompanyIDs = nil
	for c := 0; c < 10; c++ {
		id := start.Input.CompanyIDs[0] + int64(c)
		over.Input.CompanyIDs = append(over.Input.CompanyIDs, id)
		over.Input.URLs = append(over.Input.URLs, sourcingai.CompanyURLs{CompanyID: id, URLs: []string{"https://a.example.invalid/1", "https://a.example.invalid/2", "https://a.example.invalid/3"}})
	}
	if status, body := f.request(t, "POST", CallPath, token.Token, call(string(authz.SourcingAIStart), over), nil); status != 400 {
		t.Fatal("30 URLs passed a 10-URL cap", status, body)
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_runs`) != 0 {
		t.Fatal("a refused AI start created a run")
	}
	// A legal screen run with an explicit keyword still starts.
	legal := start
	legal.Input.Filters.IncludeAll = []sourcing.Keyword{{Term: "bakery", Match: "exact"}}
	legal.IdempotencyKey = "acq-ai-legal-0001"
	if status, body := f.request(t, "POST", CallPath, token.Token, call(string(authz.SourcingAIStart), legal), nil); status != 200 {
		t.Fatal("legal keyword screen refused", status, body)
	}
}

// Review of 9f43232: without explicit URLs the native research fetches the
// home, contact and about pages of every company with a domain, so 10
// companies meant 30 pages. The profile now caps the pages actually fetched,
// defaults included; the UI keeps the native strategy limits.
func TestAcquisitionAIPageCapCountsDefaultPages(t *testing.T) {
	f := aiHTTPFixture(t, true)
	t.Setenv("BILLIONMAIL_OKWHIP_U5_RESEARCH_ENABLED", "true")
	start := seedAIHTTP(t, f)
	ctx := context.Background()
	store := sourcing.NewStore(f.db)
	ids := append([]int64{}, start.Input.CompanyIDs...)
	for i := 1; i < 10; i++ {
		actor := sourcing.Actor{ID: f.owner.AccountID, Label: "ui:synthetic", Source: "ui", Owner: true, IdempotencyKey: fmt.Sprintf("ai-page-seed-%02d", i)}
		c, err := store.CreateCompany(ctx, start.Input.StrategyID, 1, sourcing.CompanyInput{Name: fmt.Sprintf("Synthetic Bakery %d", i), Domain: fmt.Sprintf("b%d.example.invalid", i), Country: "US", EntityRole: "buyer", CompanyType: "bakery"}, actor)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, c.Company.ID)
	}
	noDomain, err := store.CreateCompany(ctx, start.Input.StrategyID, 1, sourcing.CompanyInput{Name: "No Domain Bakery", Country: "US", EntityRole: "buyer", CompanyType: "bakery"}, sourcing.Actor{ID: f.owner.AccountID, Label: "ui:synthetic", Source: "ui", Owner: true, IdempotencyKey: "ai-page-seed-nodomain"})
	if err != nil {
		t.Fatal(err)
	}
	input := func(companies []int64, urls []sourcingai.CompanyURLs) sourcingai.StartInput {
		in := start.Input
		in.Mode, in.CompanyIDs, in.URLs, in.SupplierName, in.ModelID = "research", companies, urls, "deepseek", "synthetic-missing"
		return in
	}
	for _, c := range []struct {
		name  string
		in    sourcingai.StartInput
		pages int
	}{
		{"10 companies, no explicit URLs", input(ids, []sourcingai.CompanyURLs{}), 30},
		{"4 companies, no explicit URLs", input(ids[:4], []sourcingai.CompanyURLs{}), 12},
		{"3 companies, no explicit URLs", input(ids[:3], []sourcingai.CompanyURLs{}), 9},
		{"3 default + 1 explicit URL", input(ids[:4], []sourcingai.CompanyURLs{{CompanyID: ids[3], URLs: []string{"https://b3.example.invalid/x"}}}), 10},
		{"no domain fetches nothing", input([]int64{noDomain.Company.ID}, []sourcingai.CompanyURLs{}), 0},
		{"screening fetches nothing", func() sourcingai.StartInput {
			in := input(ids, []sourcingai.CompanyURLs{})
			in.Mode = "screen"
			return in
		}(), 0},
	} {
		got, err := acquisitionAIPages(ctx, f.db, c.in)
		if err != nil || got != c.pages {
			t.Fatalf("%s: pages=%d want %d err=%v", c.name, got, c.pages, err)
		}
	}

	t.Setenv(authz.AcquisitionMCPEnv, "true")
	token := acquisitionToken(t, f, "codex-acquire")
	request := func(in sourcingai.StartInput, key string) (int, map[string]any) {
		in.Filters.IncludeAll = []sourcing.Keyword{{Term: "bakery", Match: "exact"}}
		f.exec(t, `DELETE FROM okwhip_agent_limits`)
		return f.request(t, "POST", CallPath, token.Token, call(string(authz.SourcingAIStart), sourcingconsole.AIStartArgs{Input: in, IdempotencyKey: key}), nil)
	}
	before := f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_runs`)
	for _, c := range []struct {
		in  sourcingai.StartInput
		key string
	}{
		{input(ids, []sourcingai.CompanyURLs{}), "acq-pages-ten-co-1"},
		{input(ids[:4], []sourcingai.CompanyURLs{}), "acq-pages-four-co1"},
	} {
		status, body := request(c.in, c.key)
		if status != 400 || body["error"].(map[string]any)["code"] != "INVALID_ARGUMENT" {
			t.Fatal("default pages passed the 10-page cap", status, body)
		}
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_runs`) != before {
		t.Fatal("a refused research run was created")
	}
	// Within the cap the profile does not refuse; the native path decides
	// (here: no saved model, so it is not an argument error).
	status, body := request(input(ids[:3], []sourcingai.CompanyURLs{}), "acq-pages-three-c1")
	if status == 400 {
		t.Fatal("9 default pages refused by the profile", status, body)
	}
	t.Logf("within the cap the native path answered %d %v", status, body["error"])
}
