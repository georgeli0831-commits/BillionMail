package agenthttp

import (
	"billionmail-core/internal/service/email_template"
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gogf/gf/v2/database/gdb"
)

func draftFixture(t *testing.T) *httpFixture {
	f := newHTTPFixturePrefix(t, "mcpdraft")
	f.exec(t, `CREATE TABLE email_templates(id SERIAL PRIMARY KEY,temp_name VARCHAR(255) UNIQUE,add_type SMALLINT NOT NULL,content TEXT NOT NULL,render TEXT,chat_id TEXT,create_time INT,update_time INT)`)
	f.exec(t, `ALTER TABLE email_tasks ADD COLUMN template_id INT`)
	f.exec(t, `ALTER TABLE api_templates ADD COLUMN template_id INT`)
	t.Setenv(authz.DraftAuthoringEnv, "true")
	return f
}

func draftToken(t *testing.T, f *httpFixture, client string) agent.IssuedToken {
	t.Helper()
	token, err := agent.NewStore(f.db).Issue(context.Background(), f.owner, agent.IssueInput{ClientID: client, Scopes: []string{string(authz.EmailDraftCreate), string(authz.EmailDraftGet), string(authz.EmailDraftUpdate)}, Confirm: true, IdempotencyKey: "synthetic-issue-" + client})
	if err != nil {
		t.Fatal(err)
	}
	if token.ExpiresAt-token.CreatedAt != agent.DraftLifetime {
		t.Fatal("draft token lifetime")
	}
	return token
}

func draftCall(t *testing.T, f *httpFixture, token agent.IssuedToken, tool authz.Action, args any) (int, map[string]any) {
	t.Helper()
	return f.request(t, "POST", CallPath, token.Token, call(string(tool), args), nil)
}

func TestDraftAuthoringIsolatedLifecycle(t *testing.T) {
	f := draftFixture(t)
	token := draftToken(t, f, "codex-drafts")
	other := draftToken(t, f, "claude-drafts")
	status, catalog := f.request(t, "GET", CatalogPath, token.Token, nil, nil)
	if status != 200 || len(catalog["tools"].([]any)) != 3 {
		t.Fatal("draft-only catalog", status, catalog)
	}
	for _, item := range catalog["tools"].([]any) {
		tool := item.(map[string]any)
		if !authz.IsDraftAction(authz.Action(tool["name"].(string))) || tool["annotations"].(map[string]any)["openWorldHint"] != false {
			t.Fatal("scope expansion", tool)
		}
	}
	input := email_template.MCPDraftInput{Name: "Synthetic culinary draft", HTML: `<p>Hello {{ UnsubscribeURL . }}</p><img src="https://example.invalid/product.jpg" alt="Food preparation">`, IdempotencyKey: "draft-create-key-1"}
	status, created := draftCall(t, f, token, authz.EmailDraftCreate, input)
	if status != 200 {
		t.Fatal("create", status, created)
	}
	first := created["result"].(map[string]any)
	id := int(first["draft_id"].(float64))
	if first["created"] != true || first["html"] != input.HTML || first["delivery_enabled"] != false {
		t.Fatal(first)
	}
	if status, _ := draftCall(t, f, token, authz.EmailDraftGet, map[string]any{"template_id": first["template_id"]}); status != 400 {
		t.Fatal("native template lookup accepted", status)
	}
	status, replay := draftCall(t, f, token, authz.EmailDraftCreate, input)
	if status != 200 || replay["result"].(map[string]any)["created"] != false || f.count(t, `SELECT COUNT(*) FROM email_templates`) != 1 {
		t.Fatal("idempotent create", status, replay)
	}
	input.HTML = "<p>Different request under same key</p>"
	if status, _ := draftCall(t, f, token, authz.EmailDraftCreate, input); status != 409 {
		t.Fatal("idempotency conflict", status)
	}
	if status, _ := draftCall(t, f, other, authz.EmailDraftGet, map[string]any{"draft_id": id}); status != 403 {
		t.Fatal("cross-client read", status)
	}
	update := email_template.MCPDraftUpdate{DraftID: id, IdempotencyKey: "draft-update-key-1", ExpectedVersion: 1, ExpectedHash: first["revision_hash"].(string), Name: input.Name, HTML: "<p>Updated culinary draft</p>"}
	if status, _ := draftCall(t, f, other, authz.EmailDraftUpdate, update); status != 403 {
		t.Fatal("cross-client update", status)
	}
	status, updated := draftCall(t, f, token, authz.EmailDraftUpdate, update)
	if status != 200 || updated["result"].(map[string]any)["version"] != float64(2) {
		t.Fatal("update", status, updated)
	}
	if status, replay := draftCall(t, f, token, authz.EmailDraftUpdate, update); status != 200 || replay["result"].(map[string]any)["template_id"] != updated["result"].(map[string]any)["template_id"] {
		t.Fatal("update replay", status, replay)
	}
	update.IdempotencyKey = "stale-update-key-2"
	if status, _ := draftCall(t, f, token, authz.EmailDraftUpdate, update); status != 409 {
		t.Fatal("stale update", status)
	}
	current := updated["result"].(map[string]any)
	update.ExpectedVersion, update.ExpectedHash = 2, current["revision_hash"].(string)
	currentTemplateID := current["template_id"].(float64)
	f.exec(t, `UPDATE email_templates SET content='<p>Owner UI edit</p>' WHERE id=?`, currentTemplateID)
	if status, _ := draftCall(t, f, token, authz.EmailDraftUpdate, update); status != 409 {
		t.Fatal("UI edit lost", status)
	}
	status, got := draftCall(t, f, token, authz.EmailDraftGet, map[string]any{"draft_id": id})
	if status != 200 || got["result"].(map[string]any)["html"] != "<p>Owner UI edit</p>" {
		t.Fatal("get reflects UI", status, got)
	}
	update.ExpectedHash = got["result"].(map[string]any)["revision_hash"].(string)
	f.exec(t, `UPDATE email_tasks SET template_id=? WHERE id=7`, currentTemplateID)
	if status, copy := draftCall(t, f, token, authz.EmailDraftUpdate, update); status != 200 || copy["result"].(map[string]any)["template_id"] == currentTemplateID {
		t.Fatal("must fork linked template", status, copy)
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_agent_calls WHERE client_id=? AND tool IN ('email_draft_create','email_draft_update') AND status='success' AND result_ref LIKE 'sha256:%'`, token.ClientID) != 5 {
		t.Fatal("atomic success audit")
	}
}

func TestDraftAuthoringDenyBoundaries(t *testing.T) {
	f := draftFixture(t)
	token := draftToken(t, f, "codex-drafts")
	args := map[string]any{"name": "Synthetic", "html": "<p>HTML</p>", "idempotency_key": "boundary-key-1"}
	for _, legacy := range []agent.IssuedToken{f.first, f.second} {
		if status, _ := draftCall(t, f, legacy, authz.EmailDraftCreate, args); status != 403 {
			t.Fatal("old token writes", status)
		}
	}
	for _, name := range []string{"send_mail", "email_template_send", "local_ai_manage", "sourcing_search_preview", "sourcing_ai_start", "sourcing_contacts_add", "agent_token_issue", "settings_get", "suppression_add"} {
		if status, _ := draftCall(t, f, token, authz.Action(name), map[string]any{}); status != 403 {
			t.Fatal("draft escaped", name, status)
		}
	}
	for _, extra := range []string{"path", "route", "file", "recipient", "provider", "account_id", "client_id"} {
		args[extra] = "untrusted"
		if status, _ := draftCall(t, f, token, authz.EmailDraftCreate, args); status != 400 {
			t.Fatal("additional property", extra, status)
		}
		delete(args, extra)
	}
	args["html"] = strings.Repeat("x", email_template.MCPDraftHTMLLimit+1)
	if status, _ := draftCall(t, f, token, authz.EmailDraftCreate, args); status != 400 {
		t.Fatal("HTML cap", status)
	}
	args["html"] = "<p>Safe</p>"
	t.Setenv(authz.DraftAuthoringEnv, "false")
	if status, _ := draftCall(t, f, token, authz.EmailDraftCreate, args); status != 401 {
		t.Fatal("disabled authoring still works", status)
	}
	if f.count(t, `SELECT COUNT(*) FROM email_templates`) != 0 {
		t.Fatal("denials wrote a template")
	}
}

func TestDraftTokenPurposeAndSocketBinding(t *testing.T) {
	f := draftFixture(t)
	t.Setenv(agent.RemoteModeEnv, agent.RemoteMode)
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "production-v1")
	store := agent.NewStore(f.db)
	for _, input := range []agent.IssueInput{
		{ClientID: "codex-drafts", Scopes: []string{string(authz.EmailDraftCreate)}, ValidDays: 2},
		{ClientID: "codex-drafts", Scopes: []string{string(authz.EmailDraftCreate), "sourcing_search_preview"}},
		{ClientID: "codex-remote", Scopes: []string{string(authz.EmailDraftCreate)}},
		{ClientID: "arbitrary-client", Scopes: []string{string(authz.EmailDraftCreate)}},
	} {
		input.Confirm, input.IdempotencyKey = true, "invalid-issue-profile"
		if _, err := store.Issue(context.Background(), f.owner, input); err == nil {
			t.Fatal("invalid issue accepted", input.ClientID)
		}
	}
	token := draftToken(t, f, "codex-drafts")
	read, err := issueRemote(f, "codex-remote", readOnlyBasics, 7)
	if err != nil {
		t.Fatal(err)
	}
	handler := SocketHandler(f.db)
	request := func(client, bearer, tool string) int {
		body, _ := json.Marshal(call(tool, map[string]any{"draft_id": 1}))
		req := httptest.NewRequest(http.MethodPost, "http://"+SocketHost+CallPath, strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set(RemoteHeader, client)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w.Code
	}
	if got := request("claude-drafts", token.Token, string(authz.EmailDraftGet)); got != 401 {
		t.Fatal("crossed SSH key/token", got)
	}
	if got := request("codex-remote", read.Token, string(authz.EmailDraftCreate)); got != 403 {
		t.Fatal("readonly scope expanded", got)
	}
	if got := request("codex-drafts", token.Token, "send_mail"); got != 403 {
		t.Fatal("draft delivery", got)
	}
	t.Setenv(authz.DraftAuthoringEnv, "false")
	if got := request("codex-drafts", token.Token, string(authz.EmailDraftGet)); got != 403 {
		t.Fatal("disabled socket authoring", got)
	}
}

func TestDraftAuditFailureRollsBackSharedTemplateWrite(t *testing.T) {
	f := draftFixture(t)
	store := email_template.MCPDraftStore{DB: f.db}
	input := email_template.MCPDraftInput{Name: "Synthetic rollback", HTML: "<p>Rollback</p>", IdempotencyKey: "rollback-key-1"}
	failure := errors.New("synthetic audit failure")
	_, err := store.Create(context.Background(), "codex-drafts", input, func(context.Context, gdb.TX, email_template.MCPDraft) error {
		return failure
	})
	if !errors.Is(err, failure) || f.count(t, `SELECT COUNT(*) FROM email_templates`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_mcp_drafts`) != 0 {
		t.Fatal("shared service escaped transaction", err)
	}
}
