package agenthttp

// Controlled import and classification MCP profile: two dedicated one-day
// clients may preview and commit parsed rows (customs or other licensed
// sources) and add classification evidence, with fixed caps. Company fields
// are never overwritten; approval, company edits, contacts, the customs
// default strategy, taxonomy writes and every send stay out.

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/customerbatch"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingconsole"
)

func importScopes() []string {
	out := []string{}
	for _, action := range authz.ImportMCPActions() {
		out = append(out, string(action))
	}
	return out
}

func TestImportMCPProfileIsClosedBoundedAndNeverOverwrites(t *testing.T) {
	f := sourcingFixture(t)
	for _, statement := range customerbatch.SchemaStatements() {
		f.exec(t, statement)
	}
	strategy := f.sourcingCall(t, string(authz.SourcingStrategiesCreate), sourcingconsole.StrategyCreateArgs{Name: "Synthetic customs strategy", Config: sourcingConfig(), IdempotencyKey: "import-mcp-strategy-1"})
	strategyID := int64(strategy["id"].(float64))
	if _, err := agent.NewStore(f.db).Issue(context.Background(), f.owner, agent.IssueInput{ClientID: "codex-import", Scopes: importScopes(), Confirm: true, IdempotencyKey: "synthetic-import-early"}); err == nil {
		t.Fatal("import scopes issued without the opt-in flag")
	}
	t.Setenv(authz.ImportMCPEnv, "true")
	token, err := agent.NewStore(f.db).Issue(context.Background(), f.owner, agent.IssueInput{ClientID: "codex-import", Scopes: importScopes(), Confirm: true, IdempotencyKey: "synthetic-issue-codex-import"})
	if err != nil || token.ExpiresAt-token.CreatedAt != 86400 {
		t.Fatal("import token must be issued for exactly one day", err)
	}
	do := func(tool authz.Action, args any) (int, map[string]any) {
		f.exec(t, `DELETE FROM okwhip_agent_limits`)
		return f.request(t, "POST", CallPath, token.Token, call(string(tool), args), nil)
	}

	status, catalog := f.request(t, "GET", CatalogPath, token.Token, nil, nil)
	if status != 200 || len(catalog["tools"].([]any)) != len(importScopes()) {
		t.Fatal("import catalog", status, catalog)
	}
	for _, name := range []string{"sourcing_companies_approve", "sourcing_companies_update", "sourcing_companies_create", "sourcing_companies_exclude", "sourcing_contacts_add", "sourcing_customs_default", "sourcing_labels_save", "suppression_add", "whatsapp_acquisition_transfer", "email_draft_create"} {
		if status, _ := do(authz.Action(name), map[string]any{}); status == 200 {
			t.Fatal("tool reachable outside the profile", name)
		}
	}
	for _, bad := range []agent.IssueInput{
		{ClientID: "claude-import", Scopes: []string{string(authz.SourcingCompaniesUpdate)}},
		{ClientID: "claude-import", Scopes: []string{string(authz.SourcingImportCommit)}, ValidDays: 7},
		{ClientID: "claude-remote", Scopes: []string{string(authz.SourcingImportCommit)}},
	} {
		bad.Confirm, bad.IdempotencyKey = true, "synthetic-import-bad-"+bad.ClientID
		if _, err := agent.NewStore(f.db).Issue(context.Background(), f.owner, bad); err == nil {
			t.Fatal("issued outside the profile", bad)
		}
	}

	rows := func(n int) [][]string {
		out := [][]string{}
		for i := 0; i < n; i++ {
			out = append(out, []string{fmt.Sprintf("Synthetic Importer %d", i), "", ""})
		}
		return out
	}
	input := func(n int) sourcing.ImportInput {
		return sourcing.ImportInput{StrategyID: strategyID, StrategyVersion: 1, SourceKind: "customs", SourceName: "Synthetic licensed customs", TermsNote: "Synthetic fixture, no customer data", TermsConfirmed: true,
			Columns: []string{"Company", "Email", "Source"}, Mapping: map[string]int{"name": 0, "email": 1, "email_source_url": 2}, Rows: rows(n), RetrievedAt: time.Now().Unix()}
	}
	if status, _ := do(authz.SourcingImportPreview, sourcingconsole.ImportPreviewArgs{Import: input(ImportMaxRows + 1)}); status != 400 {
		t.Fatal("preview over the row cap accepted", status)
	}
	if status, _ := do(authz.SourcingImportCommit, sourcingconsole.ImportArgs{Import: input(ImportMaxRows + 1), IdempotencyKey: "import-over-rows-1"}); status != 400 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_companies`) != 0 {
		t.Fatal("commit over the row cap accepted", status)
	}
	if status, body := do(authz.SourcingImportPreview, sourcingconsole.ImportPreviewArgs{Import: input(3)}); status != 200 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_companies`) != 0 {
		t.Fatal("preview", status, body)
	}
	args := sourcingconsole.ImportArgs{Import: input(3), IdempotencyKey: "import-three-rows"}
	status, first := do(authz.SourcingImportCommit, args)
	_, again := do(authz.SourcingImportCommit, args)
	if status != 200 || importResult(first)["batch_id"] != importResult(again)["batch_id"] || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_companies`) != 3 {
		t.Fatal("idempotent bounded commit", status, first, again)
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_companies WHERE status='approved'`) != 0 || f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 {
		t.Fatal("import approved candidates or wrote contacts")
	}
	if status, body := do(authz.SourcingBatchesList, map[string]any{"limit": 10}); status != 200 {
		t.Fatal("batches list", status, body)
	}

	// Classification evidence only: added as a row, company fields untouched.
	company, _ := f.db.GetOne(context.Background(), `SELECT id,version,data::text AS data,updated_at FROM okwhip_sourcing_companies ORDER BY id LIMIT 1`)
	evidence := func(field, value, key string) (int, map[string]any) {
		return do(authz.SourcingEvidenceAdd, sourcingconsole.EvidenceArgs{CompanyID: company["id"].Int64(), Version: company["version"].Int(),
			Evidence: sourcing.EvidenceInput{Field: field, Value: value, Kind: "web_page", SourceURL: "https://synthetic.example.com/about", RetrievedAt: time.Now().Unix(), Label: "fact", BasisEvidenceIDs: []int64{}}, IdempotencyKey: key})
	}
	for _, bad := range []struct{ field, value string }{{"email", "x@example.invalid"}, {"name", "Renamed"}, {"domain", "evil.example"}, {"industry", " "}, {"industry", strings.Repeat("x", ImportMaxValueLength+1)}} {
		if status, _ := evidence(bad.field, bad.value, "import-ev-bad-0001"); status != 400 {
			t.Fatal("non-classification or invalid evidence accepted", bad, status)
		}
	}
	if status, body := evidence("industry", "Automotive manufacturing", "import-ev-industry1"); status != 200 {
		t.Fatal("classification evidence", status, body)
	}
	after, _ := f.db.GetOne(context.Background(), `SELECT data::text AS data FROM okwhip_sourcing_companies WHERE id=?`, company["id"].Int64())
	if after["data"].String() != company["data"].String() {
		t.Fatal("classification evidence overwrote the company")
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_evidence WHERE company_id=? AND data->>'field'='industry'`, company["id"].Int64()) != 1 {
		t.Fatal("classification evidence not stored as a row")
	}

	// Per-token cap: commits are counted, refusals included; then 429.
	for i := 0; ; i++ {
		status, _ := do(authz.SourcingImportCommit, sourcingconsole.ImportArgs{Import: input(1), IdempotencyKey: fmt.Sprintf("import-cap-%04d", i)})
		used := f.count(t, `SELECT COUNT(*) FROM okwhip_agent_calls WHERE token_id=? AND tool='sourcing_import_commit'`, token.ID)
		if used > ImportMaxCommits {
			if status != 429 {
				t.Fatal("per-token commit cap not enforced", used, status)
			}
			break
		}
		if i > ImportMaxCommits+2 {
			t.Fatal("cap loop did not end")
		}
	}

	// Revocation and the flag cut the token off; legacy tokens gain nothing.
	if _, err := agent.NewStore(f.db).Revoke(context.Background(), f.owner, agent.RevokeInput{ID: token.ID, Confirm: true, IdempotencyKey: "synthetic-revoke-import"}); err != nil {
		t.Fatal(err)
	}
	if status, _ := f.request(t, "GET", CatalogPath, token.Token, nil, nil); status != 401 {
		t.Fatal("revoked import token accepted", status)
	}
	other, err := agent.NewStore(f.db).Issue(context.Background(), f.owner, agent.IssueInput{ClientID: "claude-import", Scopes: importScopes(), Confirm: true, IdempotencyKey: "synthetic-issue-claude-import"})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(authz.ImportMCPEnv, "false")
	if status, _ := f.request(t, "GET", CatalogPath, other.Token, nil, nil); status != 401 {
		t.Fatal("import token usable with the flag off", status)
	}
}

func importResult(body map[string]any) map[string]any {
	r, _ := body["result"].(map[string]any)
	return r
}
