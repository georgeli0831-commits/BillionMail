package agenthttp

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"billionmail-core/internal/service/okwhip/whatsappconsole"
	"context"
	"encoding/json"
	"errors"
	"github.com/gogf/gf/v2/database/gdb"
	"testing"
	"time"
)

func whatsappFixture(t *testing.T) (*httpFixture, int64) {
	t.Setenv("BILLIONMAIL_OKWHIP_W1_ENABLED", "true")
	f := sourcingFixture(t)
	for _, statement := range whatsapp.SchemaStatements() {
		f.exec(t, statement)
	}
	a := sourcing.Actor{ID: f.owner.AccountID, Label: "ui:synthetic-owner", Source: "ui", Owner: true, IdempotencyKey: "w1-test-strategy"}
	s := sourcing.NewStore(f.db)
	strategy, err := s.CreateStrategy(context.Background(), "Synthetic W1 strategy", sourcingConfig(), a)
	if err != nil {
		t.Fatal(err)
	}
	a.IdempotencyKey = "w1-test-company"
	company, err := s.CreateCompany(context.Background(), strategy.ID, strategy.Version, sourcing.CompanyInput{Name: "Synthetic W1 Bakery", Domain: "synthetic.example.invalid", EntityRole: "buyer", CompanyType: "bakery"}, a)
	if err != nil {
		t.Fatal(err)
	}
	return f, company.Company.ID
}
func TestW1MCPSharedWorkspaceAndConsentBoundaries(t *testing.T) {
	f, companyID := whatsappFixture(t)
	metadata := f.sourcingCall(t, string(authz.WhatsAppMetadata), whatsappconsole.EmptyArgs{})
	if metadata["can_send"] != false || metadata["connection_status"] != "not_configured" || metadata["official_window_status"] != "unknown" {
		t.Fatal("false connected status")
	}
	args := whatsappconsole.CreateArgs{Identity: whatsapp.IdentityInput{CompanyID: companyID, AccountRef: "sales", UserID: "synthetic-person", DisplayName: "Synthetic person"}, IdempotencyKey: "w1-mcp-create"}
	created := f.sourcingCall(t, string(authz.WhatsAppIdentitiesCreate), args)
	again := f.sourcingCall(t, string(authz.WhatsAppIdentitiesCreate), args)
	i := created["identity"].(map[string]any)
	id := int64(i["id"].(float64))
	if again["identity"].(map[string]any)["id"] != i["id"] || i["consent_status"] != "unknown" || i["phone"] != "" || f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_identities`) != 1 {
		t.Fatal("identity was not manual and idempotent")
	}
	raw, _ := json.Marshal(whatsappconsole.IDArgs{ID: id})
	result, _, err := whatsappconsole.Execute(context.Background(), f.db, f.owner, authz.WhatsAppIdentitiesGet, raw, nil)
	if err != nil || result.(whatsapp.Detail).Company.ID != companyID {
		t.Fatal("UI cannot read MCP workspace", err)
	}
	for _, value := range []string{"opted_in", "unknown"} {
		status, _ := f.request(t, "POST", CallPath, f.first.Token, call(string(authz.WhatsAppIdentitiesConsent), whatsappconsole.ConsentArgs{ID: id, Version: 1, Consent: whatsapp.ConsentInput{Status: value, Source: "Synthetic false permission", At: time.Now().Unix()}, IdempotencyKey: "w1-denied-" + value}), nil)
		if status != 403 {
			t.Fatal("MCP obtained permission", status)
		}
	}
	status, _ := f.request(t, "POST", CallPath, f.first.Token, call(string(authz.WhatsAppIdentitiesUpdate), whatsappconsole.ProfileArgs{ID: id, Version: 1, Profile: whatsapp.ProfileInput{CompanyID: companyID, DisplayName: "Agent reassignment"}, IdempotencyKey: "w1-denied-profile"}), nil)
	if status != 403 {
		t.Fatal("MCP gained UI-only company update")
	}
	draft := whatsappconsole.DraftArgs{ID: id, Version: 1, Draft: whatsapp.DraftInput{Kind: "text", Purpose: "service", Text: "Synthetic reply to an existing service enquiry"}, IdempotencyKey: "w1-mcp-service-draft"}
	saved := f.sourcingCall(t, string(authz.WhatsAppDraftsSave), draft)
	version := int(saved["identity"].(map[string]any)["version"].(float64))
	f.sourcingCall(t, string(authz.WhatsAppIdentitiesConsent), whatsappconsole.ConsentArgs{ID: id, Version: version, Consent: whatsapp.ConsentInput{Status: "opted_out", Source: "Synthetic customer exit record", At: time.Now().Unix()}, IdempotencyKey: "w1-mcp-optout"})
	draft.Version = version + 1
	draft.IdempotencyKey = "w1-blocked-draft"
	status, body := f.request(t, "POST", CallPath, f.first.Token, call(string(authz.WhatsAppDraftsSave), draft), nil)
	if status < 400 || body["result"] != nil || f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_drafts`) != 1 {
		t.Fatal("optout did not stop draft")
	}
	f.sourcingCall(t, string(authz.WhatsAppNotesAdd), whatsappconsole.NoteArgs{ID: id, Version: version + 1, Note: whatsapp.NoteInput{Direction: "inbound", Text: "Synthetic historical note after optout"}, IdempotencyKey: "w1-mcp-history-after-out"})
	if f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_prospects`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_events WHERE source<>'manual'`) != 0 {
		t.Fatal("manual workspace activated contacts or provider receipts")
	}
}
func TestW1MCPAuditFailureAndOldTokensDoNotGainScopes(t *testing.T) {
	f, companyID := whatsappFixture(t)
	verified, err := agent.NewStore(f.db).Authenticate(context.Background(), f.first.Token)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(whatsappconsole.CreateArgs{Identity: whatsapp.IdentityInput{CompanyID: companyID, AccountRef: "sales", UserID: "audit-person", DisplayName: "Synthetic"}, IdempotencyKey: "w1-atomic-fail"})
	_, _, err = whatsappconsole.Execute(context.Background(), f.db, verified.Principal, authz.WhatsAppIdentitiesCreate, raw, func(context.Context, gdb.TX, any) error { return errors.New("synthetic completion failure") })
	if err == nil || f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_identities`) != 0 || f.count(t, `SELECT COUNT(*) FROM okwhip_whatsapp_audit`) != 0 {
		t.Fatal("audit failure committed mutation")
	}
	_, _, err = whatsappconsole.Execute(context.Background(), f.db, verified.Principal, authz.WhatsAppIdentitiesCreate, raw, nil)
	if !errors.Is(err, authz.ErrActionDenied) {
		t.Fatal("MCP write without completion audit")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_W1_ENABLED", "false")
	old := f.issue(t, "w1-old-token")
	t.Setenv("BILLIONMAIL_OKWHIP_W1_ENABLED", "true")
	status, _ := f.request(t, "POST", CallPath, old.Token, call(string(authz.WhatsAppMetadata), whatsappconsole.EmptyArgs{}), nil)
	if status != 403 {
		t.Fatal("existing token gained W1 scope")
	}
	f.exec(t, `UPDATE okwhip_agent_tokens SET revoked_at=? WHERE id=?`, time.Now().Unix(), f.first.ID)
	status, _ = f.request(t, "POST", CallPath, f.first.Token, call(string(authz.WhatsAppMetadata), whatsappconsole.EmptyArgs{}), nil)
	if status < 400 {
		t.Fatal("revoked token retained W1 access")
	}
}
