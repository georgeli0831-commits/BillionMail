package agenthttp

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingai"
	"billionmail-core/internal/service/okwhip/sourcingconsole"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func aiHTTPFixture(t *testing.T, enabled bool) *httpFixture {
	t.Helper()
	t.Setenv("BILLIONMAIL_OKWHIP_U5_ENABLED", map[bool]string{true: "true", false: "false"}[enabled])
	t.Setenv("BILLIONMAIL_OKWHIP_U5_RESEARCH_ENABLED", "false")
	t.Setenv("BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED", "false")
	f := sourcingFixture(t)
	for _, statement := range sourcingai.SchemaStatements() {
		f.exec(t, statement)
	}
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	temporary := filepath.Join(t.TempDir(), "core")
	if os.Mkdir(temporary, 0700) != nil || os.Chdir(temporary) != nil {
		t.Fatal("temporary settings context unavailable")
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
	return f
}

func seedAIHTTP(t *testing.T, f *httpFixture) sourcingconsole.AIStartArgs {
	t.Helper()
	ctx := context.Background()
	store := sourcing.NewStore(f.db)
	actor := sourcing.Actor{ID: f.owner.AccountID, Label: "ui:synthetic", Source: "ui", Owner: true, IdempotencyKey: "ai-http-seed-strategy"}
	config := sourcingConfig()
	config.AllowedSources = append(config.AllowedSources, "web")
	config.MaxModelCalls, config.MaxTokens = 10, 10000
	strategy, err := store.CreateStrategy(ctx, "Synthetic AI screening", config, actor)
	if err != nil {
		t.Fatal(err)
	}
	actor.IdempotencyKey = "ai-http-seed-company"
	company, err := store.CreateCompany(ctx, strategy.ID, 1, sourcing.CompanyInput{Name: "Synthetic Bakery", Domain: "bakery.example.invalid", Country: "US", EntityRole: "buyer", CompanyType: "bakery"}, actor)
	if err != nil {
		t.Fatal(err)
	}
	return sourcingconsole.AIStartArgs{Input: sourcingai.StartInput{StrategyID: strategy.ID, StrategyVersion: 1, CompanyIDs: []int64{company.Company.ID}, Filters: strategy.Config.Filters, Mode: "screen", URLs: []sourcingai.CompanyURLs{}}, IdempotencyKey: "ai-http-screen-intent"}
}

func TestAIHTTPRuntimeClientIsolationAndMissingModel(t *testing.T) {
	f := aiHTTPFixture(t, true)
	args := seedAIHTTP(t, f)
	status, catalog := f.request(t, "GET", CatalogPath, f.first.Token, nil, nil)
	if status != 200 || len(catalog["tools"].([]any)) != 18+5 {
		t.Fatal("AI catalog mismatch")
	}
	seen := map[string]bool{}
	for _, raw := range catalog["tools"].([]any) {
		tool := raw.(map[string]any)
		name := tool["name"].(string)
		if !strings.HasPrefix(name, "sourcing_ai_") {
			continue
		}
		seen[name] = true
		if tool["inputSchema"].(map[string]any)["additionalProperties"] != false {
			t.Fatal("AI tool schema open")
		}
	}
	if len(seen) != 5 {
		t.Fatal("AI action inventory changed")
	}
	first := f.sourcingCall(t, string(authz.SourcingAIStart), args)
	id := first["id"].(string)
	if first["status"] != "queued" || first["execution_mode"] != "rules_only" {
		t.Fatal("screen did not persist as local queued rules")
	}
	if retry := f.sourcingCall(t, string(authz.SourcingAIStart), args); retry["id"] != id {
		t.Fatal("AI retry duplicated task")
	}
	for _, action := range []authz.Action{authz.SourcingAIGet, authz.SourcingAIResult} {
		status, body := f.request(t, "POST", CallPath, f.second.Token, call(string(action), sourcingconsole.SearchGetArgs{RunID: id}), nil)
		if status != 400 || body["result"] != nil {
			t.Fatal("other client read private AI task")
		}
	}
	runtime, err := sourcingai.StartRuntime(context.Background(), sourcingai.NewStore(f.db))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if runtime.Stop(ctx) != nil {
			t.Error("AI runtime did not stop")
		}
	})
	deadline := time.Now().Add(5 * time.Second)
	for {
		run := f.sourcingCall(t, string(authz.SourcingAIGet), sourcingconsole.SearchGetArgs{RunID: id})
		if run["status"] == "success" {
			if run["completed"] != float64(1) || run["budget"].(map[string]any)["model_calls"] != float64(0) || run["budget"].(map[string]any)["http_requests"] != float64(0) {
				t.Fatal("local screen used external resources")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("persisted runtime did not finish", run["status"])
		}
		time.Sleep(10 * time.Millisecond)
	}
	result := f.sourcingCall(t, string(authz.SourcingAIResult), sourcingconsole.SearchGetArgs{RunID: id})
	if len(result["companies"].([]any)) != 1 || result["companies"].([]any)[0].(map[string]any)["status"] != "rules_only" {
		t.Fatal("screen result was misrepresented as AI research")
	}
	args.Input.Mode, args.Input.SupplierName, args.Input.ModelID = "research", "synthetic-missing", "missing-model"
	args.IdempotencyKey = "ai-no-model-no-queue"
	t.Setenv("BILLIONMAIL_OKWHIP_U5_RESEARCH_ENABLED", "true")
	status, body := f.request(t, "POST", CallPath, f.first.Token, call(string(authz.SourcingAIStart), args), nil)
	if status < 400 || body["error"].(map[string]any)["code"] != "NOT_CONFIGURED" || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_runs`) != 1 {
		t.Fatal("missing model queued research or unsafe error")
	}
	if f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_page_cache`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_agent_calls WHERE tool='sourcing_ai_start' AND status='success'`) != 2 {
		t.Fatal("screen/replay broke no-send/no-fetch/audit invariant")
	}
}

func TestAIHTTPAtomicAuditAndLiveScopeRevocation(t *testing.T) {
	f := aiHTTPFixture(t, true)
	args := seedAIHTTP(t, f)
	ctx := context.Background()
	identity, err := agent.NewStore(f.db).Authenticate(ctx, f.first.Token)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(args)
	failed := func(context.Context, gdb.TX, any) error { return errors.New("synthetic atomic completion failure") }
	if _, _, err := sourcingconsole.Execute(ctx, f.db, identity.Principal, authz.SourcingAIStart, raw, failed); err == nil || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_runs`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_ai_audit`) != 0 {
		t.Fatal("failed atomic completion committed AI task")
	}
	if _, _, err := sourcingconsole.Execute(ctx, f.db, identity.Principal, authz.SourcingAIStart, raw, nil); !errors.Is(err, authz.ErrActionDenied) {
		t.Fatal("missing completion accepted", err)
	}
	for _, invalid := range []string{`{"input":{"Mode":"screen"}}`, `{"run_id":null}`, `{"run_id":"a","run_id":"b"}`} {
		action := authz.SourcingAIGet
		if strings.Contains(invalid, "input") {
			action = authz.SourcingAIStart
		}
		status, _ := f.request(t, "POST", CallPath, f.first.Token, call(string(action), json.RawMessage(invalid)), nil)
		if status != 400 {
			t.Fatal("strict AI wire rejected incorrectly", status)
		}
	}
	f.exec(t, `UPDATE okwhip_agent_tokens SET scopes='["suppression_check"]'::jsonb WHERE id=?`, f.first.ID)
	if _, _, err := sourcingconsole.Execute(ctx, f.db, identity.Principal, authz.SourcingAIStart, raw, func(context.Context, gdb.TX, any) error { return nil }); !errors.Is(err, authz.ErrActionDenied) {
		t.Fatal("cached principal bypassed live AI scope removal", err)
	}
	f.exec(t, `UPDATE okwhip_agent_tokens SET revoked_at=? WHERE id=?`, time.Now().Unix(), f.second.ID)
	status, _ := f.request(t, "POST", CallPath, f.second.Token, call(string(authz.SourcingAIMetadata), map[string]any{}), nil)
	if status != 401 {
		t.Fatal("revoked token retained AI access")
	}
}

func TestAIHTTPOldTokenNeverGainsScopesAndDisableImmediate(t *testing.T) {
	f := aiHTTPFixture(t, false)
	if len(f.first.Scopes) != 18 {
		t.Fatal("old token fixture changed")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U5_ENABLED", "true")
	status, body := f.request(t, "GET", CatalogPath, f.first.Token, nil, nil)
	if status != 200 || len(body["tools"].([]any)) != 18 {
		t.Fatal("old token gained new AI scopes")
	}
	status, _ = f.request(t, "POST", CallPath, f.first.Token, call(string(authz.SourcingAIMetadata), map[string]any{}), nil)
	if status != 403 {
		t.Fatal("old token gained AI action")
	}
	f.first = f.issue(t, "ai-explicit-opt-in")
	if len(f.first.Scopes) != 23 {
		t.Fatal("explicit AI scope issuance failed")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U5_ENABLED", "false")
	status, _ = f.request(t, "POST", CallPath, f.first.Token, call(string(authz.SourcingAIMetadata), map[string]any{}), nil)
	if status != 403 {
		t.Fatal("AI disabled flag was not live")
	}
}
