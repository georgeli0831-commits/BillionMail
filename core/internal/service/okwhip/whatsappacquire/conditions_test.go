package whatsappacquire

import (
	"billionmail-core/internal/service/okwhip/channelcontact"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func filters() sourcing.Filters {
	return sourcing.Filters{SchemaVersion: 1, Website: "any", PublicEmail: "any"}
}
func baseHit() Hit {
	return Hit{Hit: sourcingsearch.Hit{Classification: "matched", Conditions: []sourcingsearch.Condition{}}, ChannelContacts: channelcontact.Result{Contacts: []channelcontact.Contact{}, Unknown: []channelcontact.Unknown{}}, Identities: []Identity{}}
}
func TestContactConditionsNeverInventAccountsOrSource(t *testing.T) {
	cases := []struct {
		name                 string
		contacts             []channelcontact.Contact
		unknown              bool
		truncated            bool
		field, request, want string
	}{
		{name: "link", contacts: []channelcontact.Contact{{Kind: channelcontact.WhatsAppURL}}, field: "availability", request: "whatsapp_link", want: "matched"},
		{name: "phone is not WhatsApp", contacts: []channelcontact.Contact{{Kind: channelcontact.Phone}}, field: "availability", request: "whatsapp_link", want: "failed"},
		{name: "phone only", contacts: []channelcontact.Contact{{Kind: channelcontact.Phone}}, field: "availability", request: "phone_only", want: "matched"},
		{name: "link excludes phone only", contacts: []channelcontact.Contact{{Kind: channelcontact.WhatsAppURL}}, field: "availability", request: "phone_only", want: "failed"},
		{name: "empty complete", field: "availability", request: "missing", want: "matched"},
		{name: "rejected source not missing", unknown: true, field: "provenance", request: "missing", want: "unknown"},
		{name: "rejected source not sourced", unknown: true, field: "provenance", request: "sourced", want: "unknown"},
		{name: "truncated not missing", truncated: true, field: "availability", request: "missing", want: "unknown"},
		{name: "unknown link not phone only", contacts: []channelcontact.Contact{{Kind: channelcontact.Phone}}, unknown: true, field: "availability", request: "phone_only", want: "unknown"},
		{name: "proven existence despite truncation", contacts: []channelcontact.Contact{{Kind: channelcontact.WhatsAppURL}}, truncated: true, field: "availability", request: "whatsapp_link", want: "matched"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := channelcontact.Result{Contacts: c.contacts, Truncated: c.truncated}
			if c.unknown {
				r.Unknown = []channelcontact.Unknown{{Reason: "missing_source"}}
			}
			if got := contactCondition(r, c.field, c.request).Status; got != c.want {
				t.Fatalf("got %s want %s", got, c.want)
			}
		})
	}
}
func TestChannelWorkspaceFiltersAndPrecedence(t *testing.T) {
	hit := baseHit()
	hit.IdentitiesTotal = 12
	hit.Followup = Followup{OpenCount: 2, OverdueCount: 1, DoneCount: 8}
	for _, value := range []string{"open", "overdue"} {
		if got := applyChannel(hit, ChannelFilters{Availability: "any", Provenance: "any", Identity: "linked", Followup: value}, false); got.Classification != "matched" {
			t.Fatal(value, got)
		}
	}
	for _, f := range []ChannelFilters{{Availability: "any", Provenance: "any", Identity: "unlinked", Followup: "any"}, {Availability: "any", Provenance: "any", Identity: "any", Followup: "none"}} {
		if got := applyChannel(hit, f, false); got.Classification != "failed" {
			t.Fatal(got)
		}
	}
	hit.Classification = "excluded"
	if got := applyChannel(hit, normalize(StartInput{}).ChannelFilters, true); got.Classification != "excluded" {
		t.Fatal("policy overridden")
	}
	hit = baseHit()
	if got := applyChannel(hit, normalize(StartInput{}).ChannelFilters, true); got.Classification != "unknown" {
		t.Fatal("truncated records claimed matched")
	}
	hit.Followup = Followup{DoneCount: 4}
	f := normalize(StartInput{}).ChannelFilters
	f.Followup = "none"
	if got := applyChannel(hit, f, false); got.Classification != "matched" {
		t.Fatal("done task treated as open")
	}
}
func TestCanonicalContractAndValidation(t *testing.T) {
	a := sourcing.Actor{ID: 1, Label: "test", Source: "ui", IdempotencyKey: "synthetic-key"}
	in := normalize(StartInput{StrategyID: 1, StrategyVersion: 1, Filters: filters()})
	if err := validInput(in, 50, a); err != nil {
		t.Fatal(err)
	}
	for _, limit := range []int{0, 51} {
		if validInput(in, limit, a) == nil {
			t.Fatal("bad limit")
		}
	}
	in.ChannelFilters.Identity = "verified"
	if validInput(in, 1, a) == nil {
		t.Fatal("unimplemented filter accepted")
	}
	data, err := json.Marshal(Hit{Hit: sourcingsearch.Hit{CompanyID: 7}, Identities: []Identity{}})
	if err != nil || !strings.Contains(string(data), `"company_id":7`) || strings.Contains(string(data), `"Hit"`) {
		t.Fatal("DTO not flat")
	}
	run, err := json.Marshal(Run{Run: sourcingsearch.Run{ID: "run"}, ChannelFilters: ChannelFilters{Availability: "any"}})
	if err != nil || !strings.Contains(string(run), `"id":"run"`) {
		t.Fatal("run not flat")
	}
}
func TestCursorBindsRunOffsetAndSecret(t *testing.T) {
	id := strings.Repeat("a", 32)
	secret := strings.Repeat("b", 64)
	cursor := makeCursor(id, 3, secret)
	if offset, err := readCursor(id, cursor, secret, 8); err != nil || offset != 3 {
		t.Fatal(offset, err)
	}
	for _, c := range []string{cursor + "x", makeCursor(strings.Repeat("c", 32), 3, secret), makeCursor(id, 9, secret), makeCursor(id, 3, strings.Repeat("d", 64))} {
		if _, err := readCursor(id, c, secret, 8); err == nil {
			t.Fatal("bad cursor accepted")
		}
	}
}
func TestFeatureDependenciesNoProviderRequirement(t *testing.T) {
	for _, flag := range []string{"W2", "W1", "U3", "U1", "BM4"} {
		t.Setenv("BILLIONMAIL_OKWHIP_"+flag+"_ENABLED", "false")
	}
	if Enabled() || ValidateConfig() != nil {
		t.Fatal("default flag")
	}
	if !errors.Is(NewStore(nil).ready(), ErrDisabled) {
		t.Fatal("disabled access")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_W2_ENABLED", "true")
	if ValidateConfig() == nil {
		t.Fatal("missing deps")
	}
	for _, flag := range []string{"W1", "U3", "U1", "BM4"} {
		t.Setenv("BILLIONMAIL_OKWHIP_"+flag+"_ENABLED", "true")
	}
	for _, flag := range []string{"U3_SEARCH", "U5"} {
		t.Setenv("BILLIONMAIL_OKWHIP_"+flag+"_ENABLED", "false")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_BRAVE_API_KEY", "")
	if ValidateConfig() != nil {
		t.Fatal("local acquisition depended on provider")
	}
}

func TestContactBatchRowMustMatchOwningCompany(t *testing.T) {
	r := record{importBatchID: 5, importRow: 2, detail: sourcing.CompanyDetail{Company: sourcing.Company{ID: 1, StrategyID: 8}, ImportBatches: []sourcing.ImportBatch{{ID: 5, StrategyID: 8, RowCount: 2}}, Evidence: []sourcing.Evidence{{ID: 2, CompanyID: 1, EvidenceInput: sourcing.EvidenceInput{Field: "phone", Value: "+12025550100", Label: "fact", ImportBatchID: 5, ImportRow: 3}}}}}
	result := extractContacts(r)
	if len(result.Contacts) != 0 || len(result.Unknown) != 1 || result.Unknown[0].Provenance.ImportRow != 3 {
		t.Fatal("foreign row became sourced", result)
	}
	r.detail.Evidence[0].ImportRow = 2
	result = extractContacts(r)
	if len(result.Contacts) != 1 || len(result.Unknown) != 0 {
		t.Fatal("actual row refused", result)
	}
}
