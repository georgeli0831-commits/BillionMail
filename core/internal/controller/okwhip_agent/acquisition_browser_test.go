package okwhip_agent_test

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"testing"
	"time"
)

func seedBrowserAcquisition(t *testing.T, f *ownerFixture) {
	t.Helper()
	ctx := context.Background()
	row, err := f.db.GetOne(ctx, `SELECT account_id FROM account WHERE username='fixture-admin'`)
	if err != nil {
		t.Fatal(err)
	}
	a := sourcing.Actor{ID: row["account_id"].Int64(), Label: "ui:synthetic-browser", Source: "ui", Owner: true}
	rows, err := f.db.GetAll(ctx, `SELECT id,version,name FROM okwhip_sourcing_companies ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range rows {
		name := c["name"].String()
		field, value := "whatsapp_url", "https://wa.me/12025550100"
		if name == "Synthetic Unknown Buyer" {
			field, value = "phone", "+1 (202) 555-0101"
		}
		a.IdempotencyKey = "w2-browser-contact-" + c["id"].String()
		_, err := sourcing.NewStore(f.db).AddEvidence(ctx, c["id"].Int64(), c["version"].Int(), sourcing.EvidenceInput{Field: field, Value: value, Kind: "web_page", SourceURL: "https://synthetic.example.invalid/contact", RetrievedAt: time.Now().Unix(), Excerpt: "SYNTHETIC QA fixture, no real customer: " + value, Label: "fact", BasisEvidenceIDs: []int64{}}, a)
		if err != nil {
			t.Fatal(err)
		}
	}
}
