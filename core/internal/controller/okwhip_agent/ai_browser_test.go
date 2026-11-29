package okwhip_agent_test

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingai"
	"context"
	"testing"
	"time"
)

// This fixture starts the real rules-only worker. Research is explicitly off;
// the synthetic facts and scores do not describe real customers or mail checks.
func startBrowserAI(t *testing.T, f *ownerFixture) {
	t.Helper()
	ctx := context.Background()
	row, err := f.db.GetOne(ctx, `SELECT account_id FROM account WHERE username='fixture-admin'`)
	if err != nil || row.IsEmpty() {
		t.Fatal("synthetic browser owner missing")
	}
	actor := sourcing.Actor{ID: row["account_id"].Int64(), Label: "ui:synthetic-browser", Source: "ui", Owner: true, IdempotencyKey: "u5-browser-strategy"}
	config := u3Config()
	config.AllowedSources = append(config.AllowedSources, "web")
	config.Products = []string{"whipped cream"}
	config.MaxModelCalls, config.MaxTokens = 2, 100000
	store := sourcing.NewStore(f.db)
	strategy, err := store.CreateStrategy(ctx, "合成验收 · AI餐饮客户筛选", config, actor)
	if err != nil {
		t.Fatal(err)
	}
	for index, input := range []sourcing.CompanyInput{
		{Name: "Synthetic Bakery Buyer", Domain: "synthetic.example.invalid", Country: "US", EntityRole: "buyer", CompanyType: "bakery", Products: []string{"whipped cream"}},
		{Name: "Synthetic Unknown Buyer", Country: "US", EntityRole: "unknown", CompanyType: "unknown"},
		{Name: "Synthetic Freight Forwarder", Country: "US", EntityRole: "forwarder", CompanyType: "unknown"},
	} {
		actor.IdempotencyKey = []string{"u5-browser-buyer", "u5-browser-unknown", "u5-browser-forwarder"}[index]
		if _, err = store.CreateCompany(ctx, strategy.ID, strategy.Version, input, actor); err != nil {
			t.Fatal(err)
		}
	}
	runtime, err := sourcingai.StartRuntime(ctx, sourcingai.NewStore(f.db))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stop, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if runtime.Stop(stop) != nil {
			t.Error("synthetic AI rules runtime did not stop")
		}
	})
}
