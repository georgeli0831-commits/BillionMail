package agenthttp

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingconsole"
	"context"
	"encoding/json"
	"errors"
	"github.com/gogf/gf/v2/database/gdb"
	"testing"
	"time"
)

func sourcingFixture(t *testing.T) *httpFixture {
	t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "true")
	f := newHTTPFixture(t)
	f.exec(t, `CREATE TABLE bm_contact_groups(id BIGINT PRIMARY KEY,name TEXT)`)
	f.exec(t, `INSERT INTO bm_contact_groups VALUES(1,'Synthetic foodservice')`)
	f.exec(t, `CREATE TABLE bm_contacts(id BIGSERIAL PRIMARY KEY,email TEXT NOT NULL,group_id BIGINT NOT NULL,active INT NOT NULL DEFAULT 1,status INT NOT NULL DEFAULT 1,create_time BIGINT,UNIQUE(group_id,email))`)
	for _, statement := range sourcing.SchemaStatements() {
		f.exec(t, statement)
	}
	return f
}

func sourcingConfig() sourcing.StrategyConfig {
	return sourcing.StrategyConfig{GroupID: 1, Products: []string{}, BuyerRoles: []string{}, Exclusions: []string{}, AllowedSources: []string{"customs", "manual"}, RequiredFields: []string{}, MaxCompanies: 100, MaxQueries: 10, MaxPages: 10, MaxModelCalls: 0, MaxTokens: 0, ReviewMode: "owner", Filters: sourcing.Filters{SchemaVersion: 1, IncludeAll: []sourcing.Keyword{}, IncludeAny: []sourcing.Keyword{}, Exclude: []sourcing.Keyword{}, Countries: []string{}, States: []string{}, CompanyTypes: []string{}, Industries: []string{}, SizeBands: []string{}, Purchase: sourcing.PurchaseFilters{Products: []string{}, HSCodes: []string{}}, Website: "any", PublicEmail: "any"}}
}

func (f *httpFixture) sourcingCall(t *testing.T, tool string, args any) map[string]any {
	t.Helper()
	status, body := f.request(t, "POST", CallPath, f.first.Token, call(tool, args), nil)
	if status != 200 {
		t.Fatalf("sourcing tool %s failed safely with status %d", tool, status)
	}
	return body["result"].(map[string]any)
}

func TestU3MCPSharedImportAndOwnerBoundary(t *testing.T) {
	f := sourcingFixture(t)
	status, body := f.request(t, "GET", CatalogPath, f.first.Token, nil, nil)
	if status != 200 || len(body["tools"].([]any)) != 18 {
		t.Fatal("U3 catalog mismatch")
	}
	strategy := f.sourcingCall(t, string(authz.SourcingStrategiesCreate), sourcingconsole.StrategyCreateArgs{Name: "Synthetic source strategy", Config: sourcingConfig(), IdempotencyKey: "sourcing-create-strategy"})
	id := int64(strategy["id"].(float64))
	raw, _ := json.Marshal(sourcingconsole.GetArgs{ID: id})
	result, _, err := sourcingconsole.Execute(context.Background(), f.db, f.owner, authz.SourcingStrategiesGet, raw, nil)
	if err != nil || result.(sourcing.Strategy).ID != id {
		t.Fatal("UI failed to read MCP strategy", err)
	}
	input := sourcing.ImportInput{StrategyID: id, StrategyVersion: 1, SourceKind: "customs", SourceName: "Synthetic licensed export", TermsNote: "Synthetic fixture, no customer data", TermsConfirmed: true, Columns: []string{"Company", "Email", "Source"}, Mapping: map[string]int{"name": 0, "email": 1, "email_source_url": 2}, Rows: [][]string{{"Synthetic Bakery", "buyer@bakery.invalid", "https://bakery.invalid/contact"}, {"Synthetic no email", "", ""}}, RetrievedAt: time.Now().Unix()}
	preview := f.sourcingCall(t, string(authz.SourcingImportPreview), sourcingconsole.ImportPreviewArgs{Import: input})
	if preview["count"].(float64) != 2 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_companies`) != 0 {
		t.Fatal("preview wrote candidates")
	}
	args := sourcingconsole.ImportArgs{Import: input, IdempotencyKey: "sourcing-import-two-rows"}
	first := f.sourcingCall(t, string(authz.SourcingImportCommit), args)
	again := f.sourcingCall(t, string(authz.SourcingImportCommit), args)
	if first["batch_id"] != again["batch_id"] || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_companies`) != 2 || f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 {
		t.Fatal("import was not candidate-only and idempotent")
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_audit WHERE action='import_commit'`) != 1 {
		t.Fatal("import audit mismatch")
	}
	status, body = f.request(t, "POST", CallPath, f.first.Token, call(string(authz.SourcingCompaniesApprove), map[string]any{"id": 1, "version": 1, "contact_id": 1, "confirm": true, "idempotency_key": "forbidden-agent-approve"}), nil)
	if status != 403 || body["result"] != nil {
		t.Fatal("MCP exposed owner approval")
	}
	status, _ = f.request(t, "POST", CallPath, f.first.Token, call(string(authz.SourcingStrategiesCreate), map[string]any{"name": "No alias", "config": map[string]any{"Filters": map[string]any{}}, "idempotency_key": "nested-alias-rejected"}), nil)
	if status != 400 {
		t.Fatal("nested case alias accepted")
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_agent_calls WHERE tool='sourcing_import_commit' AND status='success'`) != 2 {
		t.Fatal("idempotent replay was not separately audited")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "false")
	status, body = f.request(t, "GET", CatalogPath, f.first.Token, nil, nil)
	if status != 200 || len(body["tools"].([]any)) != 5 {
		t.Fatal("disabled U3 leaked catalog")
	}
}

func TestU3MCPAuditFailureRollsBackBusiness(t *testing.T) {
	f := sourcingFixture(t)
	identity, err := agent.NewStore(f.db).Authenticate(context.Background(), f.first.Token)
	if err != nil {
		t.Fatal("synthetic auth failed")
	}
	raw, _ := json.Marshal(sourcingconsole.StrategyCreateArgs{Name: "Must roll back", Config: sourcingConfig(), IdempotencyKey: "sourcing-audit-fail"})
	_, _, err = sourcingconsole.Execute(context.Background(), f.db, identity.Principal, authz.SourcingStrategiesCreate, raw, func(context.Context, gdb.TX, any) error { return errors.New("synthetic audit failure") })
	if err == nil || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_strategies`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_audit`) != 0 {
		t.Fatal("audit failure leaked business mutation")
	}
	_, _, err = sourcingconsole.Execute(context.Background(), f.db, identity.Principal, authz.SourcingStrategiesCreate, raw, nil)
	if !errors.Is(err, authz.ErrActionDenied) {
		t.Fatal("MCP write without completion audit allowed")
	}
}
