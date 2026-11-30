package agenthttp

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func localSearchFixture(t *testing.T) (*httpFixture, agent.IssuedToken, agent.Identity) {
	t.Helper()
	f := newHTTPFixture(t) // legacy identities are issued before the new gate.
	for _, flag := range []string{"BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED"} {
		t.Setenv(flag, "true")
	}
	t.Setenv(agent.SearchDailyLimitEnv, "5")
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(t.TempDir(), "core")
	if err = os.Mkdir(work, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(work); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
	t.Setenv("BILLIONMAIL_AI_MASTER_KEY_FILE", filepath.Join(t.TempDir(), "master"))
	token, err := agent.NewStore(f.db).Issue(context.Background(), f.owner, agent.IssueInput{ClientID: "codex-search", Scopes: []string{string(authz.SourcingSearchConfigStatus), string(authz.SourcingSearchPreview)}, Confirm: true, IdempotencyKey: "fixture-search-issue"})
	if err != nil {
		t.Fatal(err)
	}
	identity, err := agent.NewStore(f.db).Authenticate(context.Background(), token.Token)
	if err != nil {
		t.Fatal(err)
	}
	return f, token, identity
}

func TestMCPLocalSearchCatalogScopesStatusAndGate(t *testing.T) {
	f, token, _ := localSearchFixture(t)
	t.Setenv("BILLIONMAIL_OKWHIP_W1_ENABLED", "true")
	status, catalog := f.request(t, "GET", CatalogPath, token.Token, nil, nil)
	tools, ok := catalog["tools"].([]any)
	if status != 200 || !ok || len(tools) != 2 {
		t.Fatal("search preset must see exactly two tools", status)
	}
	for _, item := range tools {
		tool := item.(map[string]any)
		if !authz.IsLocalSearchAction(authz.Action(tool["name"].(string))) {
			t.Fatal("search token saw a legacy tool")
		}
		annotations := tool["annotations"].(map[string]any)
		if tool["name"] == string(authz.SourcingSearchPreview) && (annotations["readOnlyHint"] != false || annotations["idempotentHint"] != false || annotations["openWorldHint"] != true) {
			t.Fatal("paid nonidempotent operation mislabelled")
		}
	}
	for _, probe := range []struct{ token, tool string }{{token.Token, "suppression_check"}, {token.Token, string(authz.WhatsAppDraftsSave)}, {f.first.Token, string(authz.SourcingSearchConfigStatus)}, {f.first.Token, string(authz.SourcingSearchPreview)}} {
		status, _ = f.request(t, "POST", CallPath, probe.token, call(probe.tool, map[string]any{}), nil)
		if status != 403 {
			t.Fatal("mutual scope boundary failed", probe.tool, status)
		}
	}
	legacyWA, err := agent.NewStore(f.db).Issue(context.Background(), f.owner, agent.IssueInput{ClientID: "claude-desktop", Scopes: []string{string(authz.WhatsAppMetadata), string(authz.WhatsAppDraftsSave)}, Confirm: true, IdempotencyKey: "fixture-preserved-wa"})
	if err != nil {
		t.Fatal(err)
	}
	legacyIdentity, err := agent.NewStore(f.db).Authenticate(context.Background(), legacyWA.Token)
	if err != nil || authz.Authorize(context.Background(), f.db, legacyIdentity.Principal, authz.WhatsAppDraftsSave) != nil {
		t.Fatal("legacy WA scope lost", err)
	}
	status, _ = f.request(t, "POST", CallPath, legacyWA.Token, call(string(authz.SourcingSearchPreview), map[string]any{}), nil)
	if status != 403 {
		t.Fatal("old WA token gained new search action")
	}
	status, body := f.request(t, "POST", CallPath, token.Token, call(string(authz.SourcingSearchConfigStatus), map[string]any{}), nil)
	result, ok := body["result"].(map[string]any)
	if status != 200 || !ok || len(result["providers"].([]any)) != 5 || result["provider_network_requests"] != float64(0) || result["provider_account_balance"] != "unknown" {
		t.Fatal("status not redacted or complete", status)
	}
	if _, err := os.Stat(os.Getenv("BILLIONMAIL_AI_MASTER_KEY_FILE")); !os.IsNotExist(err) {
		t.Fatal("pure status read generated a master secret")
	}
	for _, provider := range []string{"brave", "serper", "tavily", "exa", "hunter"} {
		if _, err := sourcingsearch.SetLocalSearchConfig(true, "synthetic-secret-"+provider, provider); err != nil {
			t.Fatal(err)
		}
	}
	status, body = f.request(t, "POST", CallPath, token.Token, call(string(authz.SourcingSearchConfigStatus), map[string]any{"provider": "hunter"}), nil)
	raw, _ := json.Marshal(body)
	if status != 200 || strings.Contains(string(raw), "synthetic-secret") || strings.Contains(string(raw), "encrypted_key") || !strings.Contains(string(raw), `"hasApiKey":true`) {
		t.Fatal("saved status leaked secret or lost availability")
	}
	for _, flag := range []string{"BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED", "BILLIONMAIL_OKWHIP_U3_ENABLED"} {
		t.Setenv(flag, "false")
		status, _ = f.request(t, "POST", CallPath, token.Token, call(string(authz.SourcingSearchConfigStatus), map[string]any{}), nil)
		if status != 403 {
			t.Fatal("capability disable did not revoke access", flag)
		}
		t.Setenv(flag, "true")
	}
	f.exec(t, `UPDATE okwhip_agent_tokens SET revoked_at=1 WHERE id=?`, token.ID)
	status, _ = f.request(t, "GET", CatalogPath, token.Token, nil, nil)
	if status != 401 {
		t.Fatal("revoked token retained catalog")
	}
}

func TestMCPLocalPreviewSingleAttemptDedupAuditAndNoBusinessStorage(t *testing.T) {
	f, _, identity := localSearchFixture(t)
	ctx := context.Background()
	config := func(provider ...string) (sourcingsearch.LocalSearchState, error) {
		return sourcingsearch.LocalSearchState{Provider: provider[0], Enabled: true, HasAPIKey: true}, nil
	}
	networkCalls := 0
	preview := func(ctx context.Context, input sourcingsearch.LocalProviderQuery) (sourcingsearch.LocalSearchPreview, error) {
		networkCalls++
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > localSearchTimeout || input.Provider != "brave" || input.Count != 2 {
			t.Fatal("provider deadline/parameters not preserved")
		}
		return sourcingsearch.LocalSearchPreview{Provider: "brave", Ephemeral: true, RequestsUsed: 1, Results: []sourcingsearch.LocalSearchResult{{URL: "https://company.example.invalid", Description: "synthetic-contact@example.invalid"}}}, nil
	}
	args := localSearchPreviewArgs{Provider: "brave", Query: "synthetic confidential query", Count: 2, Confirm: true, RequestID: "synthetic-preview-1"}
	raw, _ := json.Marshal(args)
	run := func() (any, error) {
		call, err := agent.NewStore(f.db).ReserveCall(ctx, identity, string(authz.SourcingSearchPreview), hash(args))
		if err != nil {
			return nil, err
		}
		return localSearchWith(ctx, f.db, identity.Principal, call, authz.SourcingSearchPreview, raw, config, preview)
	}
	result, err := run()
	if err != nil || result.(map[string]any)["may_charge"] != true || networkCalls != 1 {
		t.Fatal("explicit preview did not execute once", err)
	}
	if _, err = run(); !errors.Is(err, agent.ErrConflict) || networkCalls != 1 {
		t.Fatal("repeat paid request was not refused", err)
	}
	rows, err := f.db.GetAll(ctx, `SELECT row_to_json(a)::text AS value FROM okwhip_agent_search_attempts a UNION ALL SELECT row_to_json(c)::text FROM okwhip_agent_calls c`)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(rows)
	for _, private := range []string{args.Query, args.RequestID, "synthetic-contact@example.invalid"} {
		if strings.Contains(string(encoded), private) {
			t.Fatal("audit retained private input or contact")
		}
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_agent_search_attempts`) != 1 {
		t.Fatal("preview result was persisted or duplicate reserved")
	}
	// This fixture has no sourcing/company/contact/result tables: successful
	// preview therefore cannot depend on or write any such business storage.
	if f.count(t, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=current_schema() AND table_name LIKE 'okwhip_sourcing%'`) != 0 {
		t.Fatal("preview unexpectedly created business tables")
	}
}
