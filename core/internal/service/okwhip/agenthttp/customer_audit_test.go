package agenthttp

// Medium ④ of the independent review: the customer audit module has its own
// MCP contract with a short, explicit scope. The 15 remote read-only tools and
// the three draft tools are not extended, and no existing token gains access.

import (
	"context"
	"errors"
	"testing"

	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/customeraudit"
)

func auditFixture(t *testing.T) (*httpFixture, int64) {
	t.Helper()
	f := newHTTPFixturePrefix(t, "mcpaudit")
	for _, statement := range []string{
		`CREATE TABLE bm_contact_groups (id SERIAL PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE bm_contacts (id SERIAL PRIMARY KEY, email VARCHAR(320) NOT NULL, group_id INTEGER REFERENCES bm_contact_groups(id) ON DELETE SET NULL,
 active INTEGER DEFAULT 1, task_id INTEGER DEFAULT 0, create_time INTEGER NOT NULL DEFAULT EXTRACT(EPOCH FROM NOW()), status INTEGER DEFAULT 0,
 attribs JSONB DEFAULT '{}'::jsonb, last_active_at INTEGER DEFAULT 0, UNIQUE(group_id,email))`,
		`INSERT INTO bm_contact_groups(id,name) VALUES(1,'g1')`,
		`INSERT INTO bm_contacts(email,group_id,attribs) VALUES('x@a.example',1,'{"n":1}'),('X@a.example',1,'{"n":1}')`,
	} {
		f.exec(t, statement)
	}
	for _, statement := range customeraudit.SchemaStatements() {
		f.exec(t, statement)
	}
	ctx := context.Background()
	store := customeraudit.NewStore(f.db)
	run, err := store.CreateRun(ctx, f.owner.AccountID, customeraudit.Scope{Kinds: []string{customeraudit.KindContact}}, "mcp-audit-run-000001")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100 && (run.State == "scanning" || run.State == "pairing"); i++ {
		if run, err = store.Step(ctx, f.owner.AccountID, run.ID); err != nil {
			t.Fatal(err)
		}
	}
	if run.State != "completed" {
		t.Fatal("synthetic run did not complete", run.State)
	}
	// Set only after the legacy fixture tokens were issued: none of them can
	// have picked up the new scopes.
	t.Setenv(authz.CustomerAuditMCPEnv, "true")
	return f, run.ID
}

func auditScopes() []string {
	out := []string{}
	for _, action := range authz.CustomerAuditAgentActions() {
		out = append(out, string(action))
	}
	return out
}

func auditToken(t *testing.T, f *httpFixture, client string) agent.IssuedToken {
	t.Helper()
	token, err := agent.NewStore(f.db).Issue(context.Background(), f.owner, agent.IssueInput{ClientID: client, Scopes: auditScopes(), Confirm: true, IdempotencyKey: "synthetic-issue-" + client})
	if err != nil {
		t.Fatal(err)
	}
	if token.ExpiresAt-token.CreatedAt != agent.CustomerAuditLifetime || agent.CustomerAuditLifetime != 86400 {
		t.Fatal("customer audit token must last exactly one day")
	}
	return token
}

func TestCustomerAuditMCPIsSeparateReadOnlyAndShortLived(t *testing.T) {
	f, runID := auditFixture(t)
	token := auditToken(t, f, "codex-audit")

	// Exactly the four read-only audit tools; nothing else.
	status, catalog := f.request(t, "GET", CatalogPath, token.Token, nil, nil)
	if status != 200 || len(catalog["tools"].([]any)) != 4 {
		t.Fatal("audit-only catalog", status, catalog)
	}
	for _, item := range catalog["tools"].([]any) {
		tool := item.(map[string]any)
		hints := tool["annotations"].(map[string]any)
		if !authz.IsCustomerAuditAction(authz.Action(tool["name"].(string))) || hints["readOnlyHint"] != true || hints["destructiveHint"] != false || hints["openWorldHint"] != false {
			t.Fatal("scope expansion or write tool", tool)
		}
	}

	status, overview := f.request(t, "POST", CallPath, token.Token, call(string(authz.CustomerAuditOverview), map[string]any{}), nil)
	result, _ := overview["result"].(map[string]any)
	if status != 200 || result == nil || result["policy_version"] != customeraudit.PolicyVersion {
		t.Fatal("overview", status, overview)
	}
	if _, ok := result["models"]; ok {
		t.Fatal("overview must not expose AI configuration")
	}
	if status, body := f.request(t, "POST", CallPath, token.Token, call(string(authz.CustomerAuditRunGet), map[string]any{"run_id": runID}), nil); status != 200 || body["result"].(map[string]any)["state"] != "completed" {
		t.Fatal("run get", status, body)
	}
	if status, body := f.request(t, "POST", CallPath, token.Token, call(string(authz.CustomerAuditRuns), map[string]any{"limit": 5}), nil); status != 200 || len(body["result"].(map[string]any)["runs"].([]any)) != 1 {
		t.Fatal("runs list", status, body)
	}
	status, found := f.request(t, "POST", CallPath, token.Token, call(string(authz.CustomerAuditFindings), map[string]any{"run_id": runID, "class": "exact"}), nil)
	if status != 200 || found["result"].(map[string]any)["total"] != float64(1) {
		t.Fatal("findings", status, found)
	}
	for _, bad := range []map[string]any{{"run_id": runID, "size": 51}, {"run_id": runID, "class": "nope"}, {"run_id": 0}, {"run_id": runID, "decision": "archive"}} {
		if status, body := f.request(t, "POST", CallPath, token.Token, call(string(authz.CustomerAuditFindings), bad), nil); status != 400 {
			t.Fatal("invalid arguments accepted", bad, status, body)
		}
	}

	// No write tool exists: decisions, cleaning, undo and AI stay in the UI.
	for _, name := range []string{"customer_audit_decide", "customer_audit_auto_clean", "customer_audit_run_create", "customer_audit_ai_suggest"} {
		if status, _ := f.request(t, "POST", CallPath, token.Token, call(name, map[string]any{"run_id": runID}), nil); status == 200 {
			t.Fatal("write tool reachable", name)
		}
	}
	// The audit token reaches nothing outside its contract.
	if status, _ := f.request(t, "POST", CallPath, token.Token, call(string(authz.SuppressionCheck), map[string]any{"recipient": "x@a.example"}), nil); status != 403 {
		t.Fatal("audit token used a legacy tool", status)
	}
	// Existing tokens gained nothing.
	if status, _ := f.request(t, "POST", CallPath, f.first.Token, call(string(authz.CustomerAuditOverview), map[string]any{}), nil); status != 403 {
		t.Fatal("legacy token reached the audit contract", status)
	}
	status, legacy := f.request(t, "GET", CatalogPath, f.first.Token, nil, nil)
	for _, item := range legacy["tools"].([]any) {
		if authz.IsCustomerAuditAction(authz.Action(item.(map[string]any)["name"].(string))) || status != 200 {
			t.Fatal("legacy catalog lists an audit tool")
		}
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_agent_calls WHERE client_id='codex-audit' AND status='success' AND result_ref LIKE 'sha256:%'`) != 4 {
		t.Fatal("successful reads are audited")
	}

	// The issuer losing the admin role cuts the token off at the next call.
	f.exec(t, `DELETE FROM account_role WHERE account_id=?`, f.owner.AccountID)
	if status, _ := f.request(t, "POST", CallPath, token.Token, call(string(authz.CustomerAuditOverview), map[string]any{}), nil); status != 403 {
		t.Fatal("token outlived its issuer's admin role", status)
	}
}

func TestCustomerAuditScopesAreNeverMixedOrLongLived(t *testing.T) {
	f, _ := auditFixture(t)
	store := agent.NewStore(f.db)
	issue := func(client string, scopes []string, days int, key string) error {
		_, err := store.Issue(context.Background(), f.owner, agent.IssueInput{ClientID: client, Scopes: scopes, ValidDays: days, Confirm: true, IdempotencyKey: key})
		return err
	}
	cases := []struct {
		name   string
		client string
		scopes []string
		days   int
	}{
		{"remote read-only client", "codex-remote", auditScopes(), 0},
		{"draft client", "codex-drafts", auditScopes(), 0},
		{"legacy client", "engineering-audit", auditScopes(), 0},
		{"mixed with a legacy scope", "codex-audit", append(auditScopes(), string(authz.SuppressionCheck)), 0},
		{"mixed with a draft scope", "claude-audit", append(auditScopes(), string(authz.EmailDraftGet)), 0},
		{"longer than one day", "codex-audit", auditScopes(), 7},
	}
	for i, c := range cases {
		if err := issue(c.client, c.scopes, c.days, "synthetic-refuse-"+string(rune('a'+i))+"-0001"); !errors.Is(err, agent.ErrInvalid) {
			t.Fatalf("%s: issued (%v)", c.name, err)
		}
	}
	// A stored row that somehow exceeds one day is refused at use.
	token := auditToken(t, f, "claude-audit")
	f.exec(t, `UPDATE okwhip_agent_tokens SET expires_at=created_at+86401 WHERE id=?`, token.ID)
	if status, _ := f.request(t, "GET", CatalogPath, token.Token, nil, nil); status == 200 {
		t.Fatal("over-long audit token accepted")
	}
	// Without the owner opt-in flag the contract does not exist.
	t.Setenv(authz.CustomerAuditMCPEnv, "false")
	if authz.CustomerAuditMCPAvailable() || issue("codex-audit", auditScopes(), 0, "synthetic-flag-off-0001") == nil {
		t.Fatal("audit scopes issued without the opt-in flag")
	}
	for _, tool := range Tools() {
		if authz.IsCustomerAuditAction(authz.Action(tool.Name)) {
			t.Fatal("catalog advertises audit tools without the flag")
		}
	}
}
