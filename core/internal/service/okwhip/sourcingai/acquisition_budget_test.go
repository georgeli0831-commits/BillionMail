package sourcingai

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"fmt"
	"testing"
)

// The MCP pre-check reads domains before Start. A domain added afterwards
// must still be stopped by the stored run budget at reservePage time.
func TestAcquisitionClientRunStoresPageCapAndRuntimeRejectsEleventh(t *testing.T) {
	f := newAIFixture(t)
	ctx := context.Background()
	store := sourcing.NewStore(f.db)
	config := f.strategy.Config
	config.MaxPages = 30
	strategy, err := store.CreateStrategy(ctx, "Synthetic wide strategy", config, f.actor("wide-strategy"))
	if err != nil {
		t.Fatal(err)
	}
	ids := []int64{}
	for i := 0; i < 4; i++ {
		company, err := store.CreateCompany(ctx, strategy.ID, 1, sourcing.CompanyInput{Name: fmt.Sprintf("Synthetic cafe %d", i), Domain: fmt.Sprintf("cafe%d.example.com", i), EntityRole: "buyer", CompanyType: "unknown"}, f.actor(fmt.Sprintf("wide-company-%d", i)))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, company.Company.ID)
	}
	f.store.modelCall = func(context.Context, modelConfig, modelRequest) (modelResponse, error) {
		f.modelCalls.Add(1)
		return modelResponse{Input: 10, Output: 5, Total: 15, Content: `{"findings":[]}`}, nil
	}
	input := StartInput{StrategyID: strategy.ID, StrategyVersion: 1, CompanyIDs: ids, Filters: strategy.Config.Filters, Mode: "research", SupplierName: "synthetic", ModelID: "synthetic-model", URLs: []CompanyURLs{}}

	ui, err := f.store.Start(ctx, input, f.p, f.actor("ui-wide-start"))
	if err != nil || ui.Budget.MaxPages != 30 || ui.Budget.MaxHTTPRequests != 480 {
		t.Fatal("UI run lost its strategy page budget", err, ui.Budget.MaxPages)
	}
	if _, err := f.db.Exec(ctx, `UPDATE okwhip_sourcing_ai_runs SET status='cancelled' WHERE id=?`, ui.ID); err != nil {
		t.Fatal(err)
	}

	acquire := authz.Principal{Channel: "agent", AccountID: 1, ClientID: "claude-acquire", TokenID: 7}
	run, err := f.store.Start(ctx, input, acquire, f.actor("acquire-wide-start"))
	if err != nil || run.Budget.MaxPages != authz.AcquisitionAIMaxPages || run.Budget.MaxHTTPRequests != authz.AcquisitionAIMaxPages*16 {
		t.Fatal("acquisition run did not store the page cap", err, run.Budget.MaxPages)
	}
	row, err := f.db.GetOne(ctx, `SELECT (budget->>'max_pages')::int AS pages FROM okwhip_sourcing_ai_runs WHERE id=?`, run.ID)
	if err != nil || row["pages"].Int() != authz.AcquisitionAIMaxPages {
		t.Fatal("persisted budget differs from returned run")
	}
	f.startRuntime(t)
	done := f.wait(t, run.ID, "success", "partial", "failed")
	if f.fetchCalls.Load() != int64(authz.AcquisitionAIMaxPages) || done.Budget.Pages != authz.AcquisitionAIMaxPages {
		t.Fatal("runtime fetched past the stored acquisition page cap", f.fetchCalls.Load(), done.Budget.Pages)
	}
}
