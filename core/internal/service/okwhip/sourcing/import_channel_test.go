package sourcing

import (
	"context"
	"testing"
)

func channelImport() ImportInput {
	input := testImport()
	input.Columns = []string{"Company", "Phone", "Phone source", "WhatsApp", "WhatsApp source"}
	input.Mapping = map[string]int{"name": 0, "phone": 1, "phone_source_url": 2, "whatsapp_url": 3, "whatsapp_source_url": 4}
	input.Rows = [][]string{{"Synthetic channel buyer", " +1 (202) 555-0100 ", "https://synthetic.example.invalid/contact", "https://wa.me/12025550100?text=Hello", "https://synthetic.example.invalid/contact"}}
	return input
}

func channelImportActor(key string) Actor {
	actor := testActor(key)
	actor.Source = "mcp_rows"
	return actor
}

func TestImportExplicitChannelColumnsKeepRawDeclarations(t *testing.T) {
	input := channelImport()
	rows, preview, err := validateImport(input, channelImportActor("channel-preview"))
	if err != nil || len(preview.Errors) != 0 || len(rows) != 1 || rows[0].Values["phone"] != input.Rows[0][1] || rows[0].Values["whatsapp_url"] != input.Rows[0][3] || rows[0].Contact != nil {
		t.Fatal("channel columns lost raw values or created email contact", err)
	}
	for _, bad := range []struct {
		column int
		value  string
	}{{1, "2025550100"}, {1, "0012025550100"}, {3, "https://wa.me/+12025550100"}, {3, "https://wa.me.evil.invalid/12025550100"}, {2, "http://synthetic.example.invalid/contact"}, {4, "https://localhost/contact"}} {
		copy := channelImport()
		copy.Rows[0][bad.column] = bad.value
		_, preview, err := validateImport(copy, channelImportActor("channel-invalid"))
		if err == nil && len(preview.Errors) == 0 {
			t.Fatal("invalid channel declaration accepted")
		}
	}
	for _, sourceColumn := range []int{2, 4} {
		input.Rows[0][sourceColumn] = ""
	}
	if _, preview, err := validateImport(input, channelImportActor("channel-batch-only")); err != nil || len(preview.Errors) != 0 {
		t.Fatal("legitimate batch provenance required a fabricated URL", err)
	}
}

func TestPostgresImportedChannelsRetainBatchRowAndNeverCreateIdentity(t *testing.T) {
	s := fixture(t)
	strategy := createStrategy(t, s, "channel-import-strategy")
	input := channelImport()
	input.StrategyID, input.StrategyVersion = strategy.ID, strategy.Version
	result, err := s.CommitImport(context.Background(), input, channelImportActor("channel-import-commit"))
	if err != nil || len(result.CompanyIDs) != 1 {
		t.Fatal(err)
	}
	detail, err := s.GetCompany(context.Background(), result.CompanyIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	contacts := map[string]Evidence{}
	for _, e := range detail.Evidence {
		if e.Field == "phone" || e.Field == "whatsapp_url" {
			contacts[e.Field] = e
		}
	}
	if len(contacts) != 2 || contacts["phone"].Value != input.Rows[0][1] || contacts["whatsapp_url"].Value != input.Rows[0][3] {
		t.Fatal("imported raw contact statements lost")
	}
	for _, e := range contacts {
		if e.Label != "fact" || e.Kind != "customs_shipment" || e.ImportBatchID != result.BatchID || e.ImportRow != 2 || e.RetrievedAt != input.RetrievedAt || e.SourceURL != "https://synthetic.example.invalid/contact" {
			t.Fatal("channel provenance became a fetched verification")
		}
	}
	if count(t, s.DB, "okwhip_sourcing_contacts") != 0 || count(t, s.DB, "bm_contacts") != 0 || len(detail.ImportBatches) != 1 {
		t.Fatal("imported channel statements activated sending contacts")
	}
	row, err := s.DB.GetOne(context.Background(), `SELECT to_regclass('okwhip_whatsapp_identities') AS identities`)
	if err != nil || row["identities"].String() != "" {
		t.Fatal("channel import created an identity subsystem")
	}
}
