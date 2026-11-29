package okwhip_agent_test

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"testing"
)

// Only seed a selectable synthetic company. The user exercises identity
// creation in the real manual workspace; no provider or MCP listener is started.
func seedBrowserWhatsAppCompany(t *testing.T, f *ownerFixture) {
	t.Helper()
	if f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_companies`) > 0 {
		return
	}
	ctx := context.Background()
	row, err := f.db.GetOne(ctx, `SELECT account_id FROM account WHERE username='fixture-admin'`)
	if err != nil || row.IsEmpty() {
		t.Fatal("synthetic browser owner missing")
	}
	actor := sourcing.Actor{ID: row["account_id"].Int64(), Label: "ui:synthetic-browser", Source: "ui", Owner: true, IdempotencyKey: "w1-browser-strategy"}
	store := sourcing.NewStore(f.db)
	strategy, err := store.CreateStrategy(ctx, "合成验收 · WhatsApp人工服务", u3Config(), actor)
	if err != nil {
		t.Fatal(err)
	}
	actor.IdempotencyKey = "w1-browser-company"
	if _, err = store.CreateCompany(ctx, strategy.ID, strategy.Version, sourcing.CompanyInput{Name: "Synthetic WhatsApp Bakery", Domain: "synthetic.example.invalid", Country: "US", EntityRole: "buyer", CompanyType: "bakery"}, actor); err != nil {
		t.Fatal(err)
	}
}
