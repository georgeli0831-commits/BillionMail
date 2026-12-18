package okwhip_agent_test

import (
	"billionmail-core/internal/service/okwhip/acquisitionconsole"
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/agenthttp"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"billionmail-core/internal/service/okwhip/whatsappacquire"
	"billionmail-core/internal/service/okwhip/whatsapptransfer"
	"context"
	"encoding/json"
	"errors"
	"github.com/gogf/gf/v2/database/gdb"
	"net/http/httptest"
	"testing"
	"time"
)

func acquisitionFixture(t *testing.T) (*ownerFixture, authz.Principal, sourcing.Strategy, sourcing.CompanyDetail) {
	t.Helper()
	t.Setenv("BILLIONMAIL_OKWHIP_W1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_W2_ENABLED", "true")
	f := newSourcingOwnerFixture(t)
	ctx := context.Background()
	row, err := f.db.GetOne(ctx, `SELECT account_id FROM account WHERE username='fixture-admin'`)
	if err != nil {
		t.Fatal(err)
	}
	p := authz.Principal{Channel: "ui", AccountID: row["account_id"].Int64()}
	a := sourcing.Actor{ID: p.AccountID, Label: "ui:synthetic", Source: "ui", Owner: true, IdempotencyKey: "w2-jwt-strategy"}
	s := sourcing.NewStore(f.db)
	strategy, err := s.CreateStrategy(ctx, "Synthetic WhatsApp acquisition", u3Config(), a)
	if err != nil {
		t.Fatal(err)
	}
	a.IdempotencyKey = "w2-jwt-company"
	company, err := s.CreateCompany(ctx, strategy.ID, 1, sourcing.CompanyInput{Name: "Synthetic Bakery", Country: "US", EntityRole: "buyer", CompanyType: "bakery", Domain: "bakery.example.invalid"}, a)
	if err != nil {
		t.Fatal(err)
	}
	a.IdempotencyKey = "w2-jwt-evidence"
	company, err = s.AddEvidence(ctx, company.Company.ID, company.Company.Version, sourcing.EvidenceInput{Field: "whatsapp_url", Value: "https://wa.me/12025550100", Kind: "web_page", SourceURL: "https://bakery.example.invalid/contact", RetrievedAt: time.Now().Unix(), Excerpt: "Synthetic public link https://wa.me/12025550100", Label: "fact", BasisEvidenceIDs: []int64{}}, a)
	if err != nil {
		t.Fatal(err)
	}
	return f, p, strategy, company
}
func TestW2ActualJWTAndScopedMCPSharedAcquisition(t *testing.T) {
	f, p, strategy, company := acquisitionFixture(t)
	ctx := context.Background()
	args := acquisitionconsole.StartArgs{Input: whatsappacquire.StartInput{StrategyID: strategy.ID, StrategyVersion: 1, Filters: strategy.Config.Filters, ChannelFilters: whatsappacquire.ChannelFilters{Availability: "whatsapp_link", Provenance: "sourced", Identity: "unlinked", Followup: "none"}}, Limit: 50, IdempotencyKey: "w2-jwt-snapshot"}
	path := f.origin + "/api/okwhip/v1/whatsapp/acquisition/"
	for _, role := range []string{"readonly", "agent"} {
		status, _ := whatsappWire(t, path+"start", f.apiJWT(t, role), args)
		if status != 403 {
			t.Fatalf("%s status %d", role, status)
		}
	}
	status, reply := whatsappWire(t, path+"start", f.apiJWT(t, "admin"), args)
	if status != 200 || reply["success"] != true {
		t.Fatal("owner snapshot failed", status, reply)
	}
	data := reply["data"].(map[string]any)
	runID := data["run"].(map[string]any)["id"].(string)
	if len(data["hits"].([]any)) != 1 {
		t.Fatal("actual channel filter failed")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_MCP_ENABLED", "true")
	scopes := []string{}
	for _, a := range authz.WhatsAppAcquisitionAgentActions() {
		scopes = append(scopes, string(a))
	}
	issued, err := f.store.Issue(ctx, p, agent.IssueInput{ClientID: "w2-explicit", Scopes: scopes, Confirm: true, IdempotencyKey: "w2-explicit-token"})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(nil)
	server.Config.Handler = agenthttp.Handler(f.db, server.Listener.Addr().String())
	server.Start()
	t.Cleanup(server.Close)
	call := func(token string, action authz.Action, input any) (int, map[string]any) {
		return whatsappWire(t, server.URL+agenthttp.CallPath, token, map[string]any{"tool": string(action), "arguments": input})
	}
	status, reply = call(issued.Token, authz.WhatsAppAcquisitionGet, acquisitionconsole.GetArgs{RunID: runID})
	if status != 200 || reply["result"].(map[string]any)["id"] != runID {
		t.Fatal("MCP cannot read owner snapshot", status)
	}
	status, _ = call(f.bootstrap.Token, authz.WhatsAppAcquisitionGet, acquisitionconsole.GetArgs{RunID: runID})
	if status != 403 {
		t.Fatal("old token gained W2 scope")
	}
	args.IdempotencyKey = "w2-mcp-snapshot"
	status, reply = call(issued.Token, authz.WhatsAppAcquisitionStart, args)
	if status != 200 {
		t.Fatal("MCP snapshot failed", status, reply)
	}
	mcpRun := reply["result"].(map[string]any)["run"].(map[string]any)["id"].(string)
	status, reply = whatsappWire(t, path+"results", f.apiJWT(t, "admin"), acquisitionconsole.ResultsArgs{RunID: mcpRun, Limit: 50})
	if status != 200 || reply["success"] != true {
		t.Fatal("owner cannot read MCP result")
	}
	transfer := acquisitionconsole.TransferArgs{Input: whatsapptransfer.Input{CompanyID: company.Company.ID, CompanyVersion: company.Company.Version, ContactKind: "whatsapp_url", Canonical: "https://wa.me/12025550100", AccountRef: "qa-manual", UserID: "qa-buyer", DisplayName: "Synthetic Buyer"}, IdempotencyKey: "w2-ui-transfer"}
	status, _ = call(issued.Token, authz.WhatsAppAcquisitionTransfer, transfer)
	if status != 403 {
		t.Fatal("MCP created identity")
	}
	status, reply = whatsappWire(t, path+"transfer", f.apiJWT(t, "admin"), transfer)
	if status != 200 || reply["success"] != true {
		t.Fatal("owner transfer failed", status, reply)
	}
	result := reply["data"].(map[string]any)
	identity := result["identity"].(map[string]any)
	if result["review_status"] != "pending_confirmation" || identity["consent_status"] != "unknown" || identity["official_window_status"] != "unknown" || identity["phone"] != "+12025550100" {
		t.Fatal("transfer elevated identity or consent")
	}
	status, again := whatsappWire(t, path+"transfer", f.apiJWT(t, "admin"), transfer)
	if status != 200 || again["success"] != true || f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_identities`) != 1 {
		t.Fatal("transfer not idempotent")
	}
	if f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_drafts`) != 0 {
		t.Fatal("acquisition contacted or approved customer")
	}
	f.exec(t, `UPDATE okwhip_agent_tokens SET scopes='[]'::jsonb WHERE id=?`, issued.ID)
	status, _ = call(issued.Token, authz.WhatsAppAcquisitionGet, acquisitionconsole.GetArgs{RunID: runID})
	if status != 403 && status != 401 {
		t.Fatal("live revocation failed")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_W2_ENABLED", "false")
	status, _ = whatsappWire(t, path+"get", f.apiJWT(t, "admin"), acquisitionconsole.GetArgs{RunID: runID})
	if status != 404 {
		t.Fatal("live W2 off failed")
	}
}

func TestW2TransferAtomicRollbackVersionAndPolicy(t *testing.T) {
	f, p, _, company := acquisitionFixture(t)
	ctx := context.Background()
	store := whatsapptransfer.NewStore(f.db)
	in := whatsapptransfer.Input{CompanyID: company.Company.ID, CompanyVersion: company.Company.Version, ContactKind: "whatsapp_url", Canonical: "https://wa.me/12025550100", AccountRef: "qa-manual", UserID: "qa-atomic", DisplayName: "Synthetic"}
	marker := errors.New("synthetic final audit failure")
	hookCalled := false
	actor := sourcing.Actor{ID: p.AccountID, Label: "ui:synthetic", Source: "ui", Owner: true, IdempotencyKey: "w2-ui-atomic", AfterTx: func(context.Context, gdb.TX, any) error { hookCalled = true; return marker }}
	if _, err := store.Transfer(ctx, in, actor); !hookCalled || !errors.Is(err, whatsapp.ErrUnavailable) {
		t.Fatal("atomic hook did not reject", err)
	}
	for _, table := range []string{"okwhip_whatsapp_identities", "okwhip_whatsapp_events", "okwhip_whatsapp_audit", "okwhip_whatsapp_acquisition_transfers"} {
		if f.count(t, `SELECT COUNT(*) FROM `+table) != 0 {
			t.Fatal("partial nested transfer", table)
		}
	}
	actor.AfterTx = nil
	wrong := in
	wrong.CompanyVersion++
	if _, err := store.Transfer(ctx, wrong, actor); !errors.Is(err, whatsapp.ErrConflict) {
		t.Fatal("stale company version allowed", err)
	}
	result, err := store.Transfer(ctx, in, actor)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE okwhip_sourcing_companies SET version=version+1,status='excluded' WHERE id=?`, in.CompanyID)
	if replay, err := store.Transfer(ctx, in, actor); err != nil || replay.Identity.ID != result.Identity.ID {
		t.Fatal("retry lost saved result after policy change", err)
	}
	actor.IdempotencyKey = "w2-ui-blocked"
	in.CompanyVersion++
	in.UserID = "qa-denied"
	if _, err := store.Transfer(ctx, in, actor); !errors.Is(err, whatsapp.ErrBlocked) {
		t.Fatal("excluded company bypassed", err)
	}
	raw, _ := json.Marshal(acquisitionconsole.TransferArgs{Input: in, IdempotencyKey: "w2-agent-denied"})
	if _, _, err := acquisitionconsole.Execute(ctx, f.db, authz.Principal{Channel: "mcp", AccountID: p.AccountID}, authz.WhatsAppAcquisitionTransfer, raw, nil); !errors.Is(err, authz.ErrActionDenied) {
		t.Fatal("adapter allowed agent transfer")
	}
}
