package agenthttp

// Spec D5: the customer audit MCP execution contract. Synthetic data only.

import (
	"context"
	"strings"
	"testing"

	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/customeraudit"
)

func execToken(t *testing.T, f *httpFixture, client string, scopes []authz.Action) agent.IssuedToken {
	t.Helper()
	list := []string{}
	for _, s := range scopes {
		list = append(list, string(s))
	}
	token, err := agent.NewStore(f.db).Issue(context.Background(), f.owner, agent.IssueInput{ClientID: client, Scopes: list, Confirm: true, IdempotencyKey: "synthetic-exec-" + client})
	if err != nil {
		t.Fatal(err)
	}
	if token.ExpiresAt-token.CreatedAt != agent.CustomerAuditLifetime {
		t.Fatal("execution token must last exactly one day")
	}
	return token
}

func execCall(t *testing.T, f *httpFixture, token agent.IssuedToken, tool authz.Action, args any) (int, map[string]any) {
	t.Helper()
	f.exec(t, `DELETE FROM okwhip_agent_limits`) // the per-minute client limit is not under test here
	return f.request(t, "POST", CallPath, token.Token, call(string(tool), args), nil)
}

func resultOf(body map[string]any) map[string]any {
	r, _ := body["result"].(map[string]any)
	return r
}

func TestCustomerAuditMCPExecutionLifecycle(t *testing.T) {
	f, uiRun := auditFixture(t)
	t.Setenv(authz.CustomerAuditExecEnv, "true")
	token := execToken(t, f, "codex-audit", authz.CustomerAuditAgentActions())

	status, catalog := f.request(t, "GET", CatalogPath, token.Token, nil, nil)
	if status != 200 || len(catalog["tools"].([]any)) != len(authz.CustomerAuditAgentActions()) {
		t.Fatal("catalog", status, catalog)
	}

	// A run must be narrowed by a filter; a full scan is refused.
	if status, _ := execCall(t, f, token, authz.CustomerAuditRunCreate, map[string]any{"kinds": []string{"contact"}, "idempotency_key": "create-full-01"}); status != 400 {
		t.Fatal("unfiltered run accepted", status)
	}
	create := map[string]any{"kinds": []string{"contact"}, "group_id": 1, "idempotency_key": "create-group-01"}
	status, created := execCall(t, f, token, authz.CustomerAuditRunCreate, create)
	run := resultOf(created)
	if status != 200 || run["origin_token"] != float64(token.ID) || run["origin_client"] != "codex-audit" || run["ai_budget"].(map[string]any)["calls"] != float64(customeraudit.MCPAIBudgetCalls) {
		t.Fatal("create", status, created)
	}
	runID := int64(run["id"].(float64))
	if status, again := execCall(t, f, token, authz.CustomerAuditRunCreate, create); status != 200 || int64(resultOf(again)["id"].(float64)) != runID {
		t.Fatal("idempotent create", status, again)
	}
	create["group_id"] = 2
	if status, _ := execCall(t, f, token, authz.CustomerAuditRunCreate, create); status != 409 {
		t.Fatal("same key, different scope", status)
	}
	for i := 0; i < 20; i++ {
		status, stepped := execCall(t, f, token, authz.CustomerAuditRunStep, map[string]any{"run_id": runID})
		if status != 200 {
			t.Fatal("step", status, stepped)
		}
		if resultOf(stepped)["state"] == "completed" {
			break
		}
	}

	// Runs the token did not create are out of reach, for every operation.
	for tool, args := range map[authz.Action]any{
		authz.CustomerAuditRunStep:   map[string]any{"run_id": uiRun},
		authz.CustomerAuditRunCancel: map[string]any{"run_id": uiRun},
		authz.CustomerAuditAutoClean: map[string]any{"run_id": uiRun},
		authz.CustomerAuditAISuggest: map[string]any{"run_id": uiRun, "supplier": "deepseek", "model": "m"},
	} {
		if status, _ := execCall(t, f, token, tool, args); status != 403 {
			t.Fatal("foreign run reached", tool, status)
		}
	}
	uiFinding, _ := f.db.GetValue(context.Background(), `SELECT id FROM okwhip_customer_audit_findings WHERE run_id=? LIMIT 1`, uiRun)
	if status, _ := execCall(t, f, token, authz.CustomerAuditDecide, map[string]any{"finding_id": uiFinding.Int64(), "finding_version": 1, "decision": "dismiss", "idempotency_key": "decide-foreign-1"}); status != 403 {
		t.Fatal("decided a finding of a foreign run", status)
	}

	// Recoverable clean, then undo; both act as the issuing owner.
	status, cleaned := execCall(t, f, token, authz.CustomerAuditAutoClean, map[string]any{"run_id": runID, "limit": 10})
	if status != 200 || resultOf(cleaned)["archived"] != float64(1) {
		t.Fatal("auto clean", status, cleaned)
	}
	action, _ := f.db.GetOne(context.Background(), `SELECT a.id,a.actor_id FROM okwhip_customer_audit_actions a JOIN okwhip_customer_audit_findings f ON f.id=a.finding_id WHERE f.run_id=?`, runID)
	if action["actor_id"].Int64() != f.owner.AccountID {
		t.Fatal("the actor must be the issuing owner", action.Map())
	}
	undo := map[string]any{"action_id": action["id"].Int64(), "idempotency_key": "undo-action-01"}
	if status, body := execCall(t, f, token, authz.CustomerAuditUndo, undo); status != 200 {
		t.Fatal("undo", status, body)
	}
	if status, body := execCall(t, f, token, authz.CustomerAuditUndo, undo); status != 200 || resultOf(body)["replayed"] != true {
		t.Fatal("undo replay", status, body)
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_customer_audit_archive WHERE active`) != 0 {
		t.Fatal("undo must restore visibility")
	}
	// A manual decision on the token's own finding.
	finding, _ := f.db.GetOne(context.Background(), `SELECT id,version FROM okwhip_customer_audit_findings WHERE run_id=? LIMIT 1`, runID)
	if status, body := execCall(t, f, token, authz.CustomerAuditDecide, map[string]any{"finding_id": finding["id"].Int64(), "finding_version": finding["version"].Int(), "decision": "dismiss", "idempotency_key": "decide-own-0001"}); status != 200 {
		t.Fatal("decide own", status, body)
	}
	// AI: the hard MCP budget is the run's; MCP cannot raise it (no tool), and
	// a model that is not saved is refused without a call.
	if status, _ := execCall(t, f, token, authz.CustomerAuditAISuggest, map[string]any{"run_id": runID, "supplier": "deepseek", "model": "missing"}); status == 200 || status == 403 {
		t.Fatal("unsaved model must be refused as unavailable, not run", status)
	}

	// Hard limit: at most three runs per token.
	for i, group := range []int{1, 1} {
		status, body := execCall(t, f, token, authz.CustomerAuditRunCreate, map[string]any{"kinds": []string{"contact"}, "group_id": group, "created_to": 2147483647 - i, "idempotency_key": "create-more-0" + string(rune('a'+i))})
		if status != 200 {
			t.Fatal("create within limit", status, body)
		}
		id := int64(resultOf(body)["id"].(float64))
		for j := 0; j < 20; j++ {
			if _, b := execCall(t, f, token, authz.CustomerAuditRunStep, map[string]any{"run_id": id}); resultOf(b)["state"] == "completed" {
				break
			}
		}
	}
	if status, _ := execCall(t, f, token, authz.CustomerAuditRunCreate, map[string]any{"kinds": []string{"contact"}, "group_id": 1, "created_to": 2000000000, "idempotency_key": "create-over-01"}); status != 429 {
		t.Fatal("fourth run accepted", status)
	}

	// Per-token cap on execution calls.
	f.exec(t, `INSERT INTO okwhip_agent_calls(client_id,token_id,tool,input_hash,status,created_at,updated_at) SELECT 'codex-audit',?,'customer_audit_run_step',repeat('0',64),'success',1,1 FROM generate_series(1,?)`, token.ID, MCPMaxExecCalls)
	if status, _ := execCall(t, f, token, authz.CustomerAuditRunStep, map[string]any{"run_id": runID}); status != 429 {
		t.Fatal("execution cap not enforced", status)
	}
	f.exec(t, `DELETE FROM okwhip_agent_calls WHERE created_at=1`)

	// Live revocation: the next call is refused.
	f.exec(t, `UPDATE okwhip_agent_tokens SET revoked_at=1 WHERE id=?`, token.ID)
	if status, _ := execCall(t, f, token, authz.CustomerAuditRunStep, map[string]any{"run_id": runID}); status == 200 {
		t.Fatal("revoked token executed")
	}
}

func TestCustomerAuditMCPExecutionScopesAreExplicit(t *testing.T) {
	f, _ := auditFixture(t)
	// Without the execution flag, execution scopes cannot be issued or listed.
	if _, err := agent.NewStore(f.db).Issue(context.Background(), f.owner, agent.IssueInput{ClientID: "codex-audit", Scopes: []string{string(authz.CustomerAuditDecide)}, Confirm: true, IdempotencyKey: "synthetic-noexec-1"}); err == nil {
		t.Fatal("execution scope issued without the execution flag")
	}
	for _, tool := range Tools() {
		if authz.IsCustomerAuditExecAction(authz.Action(tool.Name)) {
			t.Fatal("execution tool listed without the flag")
		}
	}
	t.Setenv(authz.CustomerAuditExecEnv, "true")
	// One scope grants exactly one operation.
	token := execToken(t, f, "claude-audit", []authz.Action{authz.CustomerAuditRunCreate})
	if status, _ := execCall(t, f, token, authz.CustomerAuditRunStep, map[string]any{"run_id": 1}); status != 403 {
		t.Fatal("step without its scope", status)
	}
	// Execution scopes never go to remote read-only, draft or legacy clients.
	for _, client := range []string{"codex-remote", "codex-drafts", "engineering-exec"} {
		if _, err := agent.NewStore(f.db).Issue(context.Background(), f.owner, agent.IssueInput{ClientID: client, Scopes: []string{string(authz.CustomerAuditDecide)}, Confirm: true, IdempotencyKey: "synthetic-exec-" + client}); err == nil {
			t.Fatal("execution scope issued to", client)
		}
	}
	// Turning the flag off again cuts an issued execution token off.
	t.Setenv(authz.CustomerAuditExecEnv, "false")
	if status, _ := execCall(t, f, token, authz.CustomerAuditRunCreate, map[string]any{"kinds": []string{"contact"}, "group_id": 1, "idempotency_key": "create-off-0001"}); status == 200 {
		t.Fatal("execution with the flag off")
	}
}

// Review of c6ff073: the scoped key was "mcp-<token>-<key>", so token 1 with
// an 8-character key gave 14 characters and the store (16–80) refused a
// legal create, decide or undo. The key is now a fixed-length digest.
func TestCustomerAuditMCPShortKeyOnTokenOne(t *testing.T) {
	f, _ := auditFixture(t)
	t.Setenv(authz.CustomerAuditExecEnv, "true")
	token := execToken(t, f, "codex-audit", authz.CustomerAuditAgentActions())
	// Give this token ID 1 (the shortest prefix); IDs have no foreign keys.
	for _, statement := range []string{
		`UPDATE okwhip_agent_tokens SET id=id+1000000 WHERE id=1`,
		`UPDATE okwhip_agent_owner_audit SET token_id=token_id+1000000 WHERE token_id=1`,
		`UPDATE okwhip_agent_calls SET token_id=token_id+1000000 WHERE token_id=1`,
	} {
		f.exec(t, statement)
	}
	f.exec(t, `UPDATE okwhip_agent_tokens SET id=1 WHERE id=?`, token.ID)
	f.exec(t, `UPDATE okwhip_agent_owner_audit SET token_id=1 WHERE token_id=?`, token.ID)
	f.exec(t, `UPDATE okwhip_agent_calls SET token_id=1 WHERE token_id=?`, token.ID)
	token.ID = 1

	status, created := execCall(t, f, token, authz.CustomerAuditRunCreate, map[string]any{"kinds": []string{"contact"}, "group_id": 1, "idempotency_key": "abcdefgh"})
	run := resultOf(created)
	if status != 200 || run["origin_token"] != float64(1) {
		t.Fatal("create with an 8-character key on token 1", status, created)
	}
	if status, again := execCall(t, f, token, authz.CustomerAuditRunCreate, map[string]any{"kinds": []string{"contact"}, "group_id": 1, "idempotency_key": "abcdefgh"}); status != 200 || resultOf(again)["id"] != run["id"] {
		t.Fatal("same key must replay the same run", status, again)
	}
	runID := int64(run["id"].(float64))
	for i := 0; i < 50; i++ {
		status, body := execCall(t, f, token, authz.CustomerAuditRunStep, map[string]any{"run_id": runID})
		if status != 200 {
			t.Fatal("step", status, body)
		}
		if resultOf(body)["state"] == "completed" {
			break
		}
	}
	status, cleaned := execCall(t, f, token, authz.CustomerAuditAutoClean, map[string]any{"run_id": runID, "limit": 10})
	if status != 200 || resultOf(cleaned)["archived"] != float64(1) {
		t.Fatal("auto clean", status, cleaned)
	}
	action, _ := f.db.GetOne(context.Background(), `SELECT a.id FROM okwhip_customer_audit_actions a JOIN okwhip_customer_audit_findings f ON f.id=a.finding_id WHERE f.run_id=?`, runID)
	if status, body := execCall(t, f, token, authz.CustomerAuditUndo, map[string]any{"action_id": action["id"].Int64(), "idempotency_key": "undo1234"}); status != 200 {
		t.Fatal("undo with an 8-character key on token 1", status, body)
	}
	finding, _ := f.db.GetOne(context.Background(), `SELECT id,version FROM okwhip_customer_audit_findings WHERE run_id=? LIMIT 1`, runID)
	if status, body := execCall(t, f, token, authz.CustomerAuditDecide, map[string]any{"finding_id": finding["id"].Int64(), "finding_version": finding["version"].Int(), "decision": "dismiss", "idempotency_key": "dec12345"}); status != 200 {
		t.Fatal("decide with an 8-character key on token 1", status, body)
	}
	for _, k := range []string{"abcdefgh", strings.Repeat("z", 48)} {
		if key, err := auditKey(1, k); err != nil || len(key) != 44 {
			t.Fatalf("scoped key must be fixed length: %q %v", key, err)
		}
	}
	if a, _ := auditKey(1, "abcdefgh"); a == mustKey(t, 2, "abcdefgh") {
		t.Fatal("keys of different tokens must differ")
	}
	for _, bad := range []string{"abcdefg", strings.Repeat("z", 49), "bad key!"} {
		if status, _ := execCall(t, f, token, authz.CustomerAuditRunCreate, map[string]any{"kinds": []string{"contact"}, "group_id": 1, "idempotency_key": bad}); status != 400 {
			t.Fatal("key outside 8–48 accepted", bad, status)
		}
	}
}

func mustKey(t *testing.T, token int64, key string) string {
	t.Helper()
	k, err := auditKey(token, key)
	if err != nil {
		t.Fatal(err)
	}
	return k
}
