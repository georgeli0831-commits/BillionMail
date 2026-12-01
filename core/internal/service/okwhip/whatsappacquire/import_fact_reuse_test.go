package whatsappacquire

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"fmt"
	"testing"
	"time"
)

func TestPostgresRepeatedImportKeepsAllWhatsAppSourceLinks(t *testing.T) {
	s, data, strategy := fixture(t)
	ctx := context.Background()
	in := sourcing.ImportInput{StrategyID: strategy.ID, StrategyVersion: strategy.Version, SourceKind: "manual", SourceName: "Synthetic channels", TermsNote: "Synthetic allowed fixture", TermsConfirmed: true, RetrievedAt: time.Now().Unix(), Columns: []string{"Name", "Domain", "Country", "Role", "Type", "Phone", "Phone source", "WhatsApp", "WhatsApp source"}, Mapping: map[string]int{"name": 0, "domain": 1, "country": 2, "entity_role": 3, "company_type": 4, "phone": 5, "phone_source_url": 6, "whatsapp_url": 7, "whatsapp_source_url": 8}, Rows: [][]string{{"Synthetic source-linked bakery", "linked.example.invalid", "US", "buyer", "bakery", "+12025550100", "https://linked.example.invalid/contact", "https://wa.me/12025550100", "https://linked.example.invalid/contact"}}}
	for i := 1; i <= 21; i++ {
		a := actor(fmt.Sprintf("wa-source-import-%d", i))
		a.Source = "mcp_rows"
		in.SourceName = fmt.Sprintf("Synthetic channels %d", i)
		if _, err := data.CommitImport(ctx, in, a); err != nil {
			t.Fatal(err)
		}
	}
	query := input(strategy)
	query.ChannelFilters.Provenance = "sourced"
	query.ChannelFilters.Availability = "whatsapp_link"
	page, err := s.Start(ctx, query, 50, actor("wa-source-read-21"))
	if err != nil || len(page.Hits) != 1 {
		t.Fatal("WA source acquisition stopped working", err, page)
	}
	contacts := page.Hits[0].ChannelContacts.Contacts
	if len(contacts) != 2 {
		t.Fatal("phone/link disappeared", contacts)
	}
	for _, contact := range contacts {
		if len(contact.Provenance) != 1 || len(contact.Provenance[0].ImportSources) != 21 || contact.SourceStatus != "source_unverified" || contact.ConsentStatus != "consent_unknown" || contact.PlatformVerified {
			t.Fatal("source history or consent boundary changed", contact)
		}
	}
	if count(t, s.DB, "okwhip_whatsapp_identities") != 0 || count(t, s.DB, "bm_contacts") != 0 {
		t.Fatal("source reuse activated contacts")
	}
}
