package channelcontact

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"encoding/json"
	"reflect"
	"testing"
)

func evidence(id int64, field, value string) sourcing.Evidence {
	return sourcing.Evidence{ID: id, CompanyID: 7, EvidenceInput: sourcing.EvidenceInput{Field: field, Value: value, Label: "fact", Kind: "web_page", SourceURL: "https://bakery.example.invalid/contact", Excerpt: "Synthetic public contact " + value, RetrievedAt: 1700000000}, CreatedAt: 1700000010}
}
func detail(entries ...sourcing.Evidence) sourcing.CompanyDetail {
	return sourcing.CompanyDetail{Company: sourcing.Company{ID: 7, StrategyID: 3}, Evidence: entries, ImportBatches: []sourcing.ImportBatch{}}
}

func TestExtractKeepsPhoneAndExplicitWhatsAppSeparateAndPreservesSources(t *testing.T) {
	phone := evidence(1, Phone, "+1 (202) 555-0100")
	second := evidence(2, Phone, "+12025550100")
	second.SourceURL = "https://bakery.example.invalid/about"
	link := evidence(3, WhatsAppURL, "https://wa.me/12025550100?text=Synthetic%20message")
	input := detail(phone, second, phone, link)
	before, _ := json.Marshal(input)
	result := Extract(input)
	if len(result.Contacts) != 2 || len(result.Unknown) != 0 || result.Truncated {
		t.Fatal("canonical deduplication merged channels or lost contacts")
	}
	first, wa := result.Contacts[0], result.Contacts[1]
	if first.Kind != Phone || first.Canonical != "+12025550100" || first.WhatsAppURL != "" || len(first.Provenance) != 2 {
		t.Fatal("plain phone became WhatsApp or sources lost")
	}
	if wa.Kind != WhatsAppURL || wa.Canonical != "https://wa.me/12025550100" || wa.PhoneE164 != first.PhoneE164 || wa.Provenance[0].RawValue != link.Value {
		t.Fatal("explicit link/source not retained")
	}
	if first.Provenance[0].RawValue != phone.Value || first.Provenance[0].Quote != phone.Excerpt || first.Provenance[0].SourceURL != phone.SourceURL || first.Provenance[0].RetrievedAt != phone.RetrievedAt || first.Provenance[0].CreatedAt != phone.CreatedAt {
		t.Fatal("source provenance changed")
	}
	for _, contact := range result.Contacts {
		if contact.SourceStatus != SourceUnverified || contact.ConsentStatus != ConsentUnknown || contact.PlatformVerified {
			t.Fatal("extraction fabricated verification or permission")
		}
	}
	after, _ := json.Marshal(input)
	if string(before) != string(after) {
		t.Fatal("pure extraction mutated company detail")
	}
}

func TestExtractImportReferenceBoundToCompanyStrategyAndRow(t *testing.T) {
	e := evidence(4, Phone, "+12025550100")
	e.SourceURL = ""
	e.ImportBatchID = 12
	e.ImportRow = 2
	input := detail(e)
	input.ImportBatches = []sourcing.ImportBatch{{ID: 12, StrategyID: 3, RowCount: 1, SourceKind: "vendor", SourceName: "Synthetic licensed file", FileName: "synthetic.csv", CanonicalPayloadSHA256: "synthetic-hash"}}
	result := Extract(input)
	if len(result.Contacts) != 1 || len(result.Unknown) != 0 || result.Contacts[0].Provenance[0].ImportSourceName != "Synthetic licensed file" || result.Contacts[0].Provenance[0].ImportPayloadSHA256 != "synthetic-hash" {
		t.Fatal("valid imported provenance lost")
	}
	for _, alter := range []func(*sourcing.CompanyDetail){
		func(d *sourcing.CompanyDetail) { d.ImportBatches = nil },
		func(d *sourcing.CompanyDetail) { d.ImportBatches[0].StrategyID = 99 },
		func(d *sourcing.CompanyDetail) { d.Evidence[0].ImportRow = 1 },
		func(d *sourcing.CompanyDetail) { d.Evidence[0].ImportRow = 3 },
		func(d *sourcing.CompanyDetail) { d.Evidence[0].ImportBatchID = -1 },
		func(d *sourcing.CompanyDetail) { d.Evidence[0].ImportBatchID = 0 },
	} {
		copy := detail(e)
		copy.ImportBatches = append([]sourcing.ImportBatch{}, input.ImportBatches...)
		alter(&copy)
		bad := Extract(copy)
		if len(bad.Contacts) != 0 || len(bad.Unknown) != 1 || bad.Unknown[0].Reason != "invalid_import_reference" {
			t.Fatal("foreign/out-of-range import reference accepted")
		}
	}
}

func TestExtractUnknownIsSeparateAndNeverSatisfiesContact(t *testing.T) {
	missing := evidence(1, Phone, "+12025550100")
	missing.SourceURL = ""
	inference := evidence(2, Phone, "+12025550100")
	inference.Label = "inference"
	foreign := evidence(3, WhatsAppURL, "https://wa.me/12025550100")
	foreign.CompanyID = 8
	invalid := evidence(4, Phone, "2025550100")
	badURL := evidence(5, Phone, "+12025550100")
	badURL.SourceURL = "https://127.0.0.1/contact"
	result := Extract(detail(missing, inference, foreign, invalid, badURL, evidence(6, "email", "synthetic@example.invalid")))
	if len(result.Contacts) != 0 || len(result.Unknown) != 5 {
		t.Fatal("unknown/inferred evidence produced a contact")
	}
	reasons := []string{}
	for _, unknown := range result.Unknown {
		reasons = append(reasons, unknown.Reason)
		if unknown.ConsentStatus != ConsentUnknown || unknown.PlatformVerified || unknown.SourceStatus != SourceUnverified {
			t.Fatal("unknown evidence granted permission")
		}
	}
	if !reflect.DeepEqual(reasons, []string{"missing_source", "not_fact", "invalid_evidence_reference", "invalid_phone", "invalid_source_url"}) {
		t.Fatal(reasons)
	}
}

func TestExtractBoundedDeterministicAndEmptyLists(t *testing.T) {
	input := detail()
	for n := 0; n < 201; n++ {
		input.Evidence = append(input.Evidence, evidence(int64(n+1), Phone, "+12025550100"))
	}
	result := Extract(input)
	if !result.Truncated || len(result.Contacts) != 1 || len(result.Contacts[0].Provenance) != 200 {
		t.Fatal("unbounded evidence extraction")
	}
	if !reflect.DeepEqual(result, Extract(input)) {
		t.Fatal("nondeterministic extraction")
	}
	empty := Extract(detail())
	if empty.Contacts == nil || empty.Unknown == nil || empty.Truncated {
		t.Fatal("empty wire lists must not become null")
	}
}

func TestUnquotedOrUndatedURLEvidenceStaysUnknown(t *testing.T) {
	for _, field := range []string{Phone, WhatsAppURL} {
		value := "+12025550100"
		if field == WhatsAppURL {
			value = "https://wa.me/12025550100?text=Original%20message"
		}
		for _, item := range []struct {
			quote  string
			at     int64
			reason string
		}{
			{"", 1700000000, "missing_quote"},
			{"unrelated cited words", 1700000000, "invalid_quote"},
			{"Synthetic " + value, 0, "missing_retrieved_at"},
		} {
			e := evidence(9, field, value)
			e.Excerpt, e.RetrievedAt = item.quote, item.at
			result := Extract(detail(e))
			if len(result.Contacts) != 0 || len(result.Unknown) != 1 || result.Unknown[0].Reason != item.reason || result.Unknown[0].Provenance.RawValue != value {
				t.Fatal("unquoted/undated URL contact treated as sourced", result)
			}
		}
	}
}

func TestImportedBatchContactKeepsDeclaredTimeAndRawValueWithoutWebQuoteClaim(t *testing.T) {
	e := evidence(9, WhatsAppURL, "https://wa.me/12025550100?text=Original%20message")
	e.ImportBatchID, e.ImportRow, e.Excerpt, e.RetrievedAt = 12, 2, "", 0
	input := detail(e)
	input.ImportBatches = []sourcing.ImportBatch{{ID: 12, StrategyID: 3, RowCount: 1, SourceKind: "vendor", SourceName: "Synthetic file statement"}}
	result := Extract(input)
	if len(result.Contacts) != 1 || result.Contacts[0].Provenance[0].RetrievedAt != 0 || result.Contacts[0].Provenance[0].Quote != "" || result.Contacts[0].Provenance[0].RawValue != e.Value || result.Contacts[0].Provenance[0].ImportBatchID != 12 {
		t.Fatal("import declaration was replaced by invented webpage quote/time", result)
	}
}

func TestPrefilledWhatsAppRawValueCannotUseCanonicalOnlyQuote(t *testing.T) {
	e := evidence(10, WhatsAppURL, "https://wa.me/12025550100?text=Original%20message")
	e.Excerpt = "https://wa.me/12025550100"
	result := Extract(detail(e))
	if len(result.Contacts) != 0 || len(result.Unknown) != 1 || result.Unknown[0].Reason != "invalid_quote" {
		t.Fatal("canonical prefix substituted for full raw link quote")
	}
}
