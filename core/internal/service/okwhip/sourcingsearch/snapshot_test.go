package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func TestPostgresSnapshotPaginationAndIdempotency(t *testing.T) {
	s, data, strategy := fixture(t)
	ctx := context.Background()
	first := candidate(t, data, strategy, "Synthetic one", "US", "buyer", "candidate-one")
	candidate(t, data, strategy, "Synthetic two", "US", "buyer", "candidate-two")
	candidate(t, data, strategy, "Synthetic three", "US", "buyer", "candidate-three")
	request := input(strategy, 1)
	page, err := s.Start(ctx, request, actor("search-snapshot"))
	if err != nil || page.Total != 3 || len(page.Hits) != 1 || page.NextCursor == "" || page.Run.Counts.Scanned != 3 || page.Run.BudgetUsed.SearchQueries != 0 || page.Run.BudgetUsed.LocalRows != 3 {
		t.Fatalf("start: %#v %v", page, err)
	}
	if page.Run.FiltersOverridden {
		t.Fatal("unchanged preset marked as ad-hoc filters")
	}
	if count(t, s.DB, "bm_contacts") != 0 {
		t.Fatal("search activated original contacts")
	}
	second, err := s.Results(ctx, page.Run.ID, page.NextCursor, 1)
	if err != nil || len(second.Hits) != 1 || second.Hits[0].CompanyID == page.Hits[0].CompanyID || second.NextCursor == "" {
		t.Fatalf("second page: %#v %v", second, err)
	}
	third, err := s.Results(ctx, page.Run.ID, second.NextCursor, 1)
	if err != nil || len(third.Hits) != 1 || third.Hits[0].CompanyID != first.Company.ID || third.NextCursor != "" {
		t.Fatalf("third page: %#v %v", third, err)
	}
	changed := first.Company.CompanyInput
	changed.Name = "Changed after snapshot"
	if _, err := data.UpdateCompany(ctx, first.Company.ID, first.Company.Version, changed, actor("candidate-after-search")); err != nil {
		t.Fatal(err)
	}
	frozen, err := s.Results(ctx, page.Run.ID, second.NextCursor, 1)
	if err != nil || frozen.Hits[0].Name != "Synthetic one" || frozen.Hits[0].CompanyVersion != 1 {
		t.Fatal("results were reread from mutable company pool")
	}
	replayed := false
	replayActor := actor("search-snapshot")
	replayActor.AfterTx = func(context.Context, gdb.TX, any) error { replayed = true; return nil }
	repeat, err := s.Start(ctx, request, replayActor)
	if err != nil || repeat.Run.ID != page.Run.ID || !replayed || count(t, s.DB, "okwhip_sourcing_search_runs") != 1 {
		t.Fatalf("replay: %#v %v", repeat, err)
	}
	request.Filters.Countries = []string{"CA"}
	if _, err := s.Start(ctx, request, actor("search-snapshot")); !errors.Is(err, ErrConflict) {
		t.Fatalf("different input same key: %v", err)
	}
	if _, err := s.Results(ctx, page.Run.ID, page.NextCursor+"x", 1); err == nil {
		t.Fatal("tampered cursor accepted")
	}
	other, err := s.Start(ctx, input(strategy, 1), actor("search-other-run"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Results(ctx, other.Run.ID, page.NextCursor, 1); err == nil {
		t.Fatal("cross-run cursor accepted")
	}
	override := input(strategy, 1)
	override.Filters.IncludeAll = []sourcing.Keyword{{Term: "Synthetic", Match: "exact"}}
	adHoc, err := s.Start(ctx, override, actor("search-ad-hoc-filters"))
	if err != nil || !adHoc.Run.FiltersOverridden || len(adHoc.Run.Filters.IncludeAll) != 1 {
		t.Fatalf("ad-hoc filters not recorded: %#v %v", adHoc, err)
	}
	unchanged, err := data.GetStrategy(ctx, strategy.ID, 0)
	if err != nil || unchanged.Version != 1 || len(unchanged.Config.Filters.IncludeAll) != 0 {
		t.Fatal("ad-hoc search silently edited the saved strategy")
	}
}

func TestPostgresUnknownsExclusionsAndSourceScope(t *testing.T) {
	s, data, strategy := fixture(t)
	ctx := context.Background()
	candidate(t, data, strategy, "Cream buyer", "US", "buyer", "candidate-match")
	candidate(t, data, strategy, "Cream unknown country", "", "buyer", "candidate-unknown")
	candidate(t, data, strategy, "Cream Canada", "CA", "buyer", "candidate-fail")
	candidate(t, data, strategy, "Cream broker", "US", "broker", "candidate-broker")
	abuse := candidate(t, data, strategy, "Cream abuse", "US", "buyer", "candidate-abuse")
	evidence := sourcing.EvidenceInput{Field: "products", Value: "recreational N2O", Kind: "web_page", SourceURL: "https://synthetic.example.invalid/products", RetrievedAt: time.Now().Unix(), Excerpt: "recreational N2O", Label: "fact"}
	if _, err := data.AddEvidence(ctx, abuse.Company.ID, abuse.Company.Version, evidence, actor("candidate-abuse-fact")); err != nil {
		t.Fatal(err)
	}
	blocked := candidate(t, data, strategy, "Cream blocked", "US", "buyer", "candidate-blocked")
	company := blocked.Company.CompanyInput
	company.Domain = "blocked.example.invalid"
	if _, err := data.UpdateCompany(ctx, blocked.Company.ID, blocked.Company.Version, company, actor("candidate-block-domain")); err != nil {
		t.Fatal(err)
	}
	if _, err := suppression.NewStore(s.DB).Add(ctx, suppression.Input{Kind: "domain", Value: "blocked.example.invalid", Reason: "Synthetic", Source: "test"}, suppression.Actor{ID: 1, IdempotencyKey: "search-policy-block"}); err != nil {
		t.Fatal(err)
	}
	other, err := data.CreateStrategy(ctx, "Other strategy", strategy.Config, actor("strategy-other"))
	if err != nil {
		t.Fatal(err)
	}
	candidate(t, data, other, "Cream foreign strategy", "US", "buyer", "candidate-foreign")
	request := input(strategy, 50)
	request.Filters.IncludeAll = []sourcing.Keyword{{Term: "cream", Match: "exact"}}
	request.Filters.Countries = []string{"US"}
	page, err := s.Start(ctx, request, actor("search-policy"))
	if err != nil || page.Run.Counts.Scanned != 6 || page.Run.Counts.Matched != 1 || page.Run.Counts.Unknown != 1 || page.Run.Counts.Failed != 1 || page.Run.Counts.Excluded != 3 || len(page.Hits) != 1 || len(page.Unknowns) != 1 {
		t.Fatalf("policy counts: %#v %v", page, err)
	}
	if page.Hits[0].Conditions[0].EvidenceStatus != "uncited" {
		t.Fatal("manual keyword record pretended to be verified")
	}
}

func TestPostgresRunRollbackAndConcurrentIntent(t *testing.T) {
	s, data, strategy := fixture(t)
	ctx := context.Background()
	candidate(t, data, strategy, "Synthetic", "US", "buyer", "candidate-rollback")
	failActor := actor("search-failing-audit")
	failActor.AfterTx = func(context.Context, gdb.TX, any) error { return errors.New("synthetic audit fault") }
	if page, err := s.Start(ctx, input(strategy, 50), failActor); err == nil || page.Run.ID != "" {
		t.Fatal("failed audit returned successful run")
	}
	for _, table := range []string{"okwhip_sourcing_search_runs", "okwhip_sourcing_search_hits", "okwhip_sourcing_search_audit"} {
		if count(t, s.DB, table) != 0 {
			t.Fatalf("failed run left %s", table)
		}
	}
	var group sync.WaitGroup
	pages := make(chan Page, 6)
	errs := make(chan error, 6)
	for index := 0; index < 6; index++ {
		group.Add(1)
		go func() {
			defer group.Done()
			page, err := s.Start(ctx, input(strategy, 50), actor("same-search-intent"))
			pages <- page
			errs <- err
		}()
	}
	group.Wait()
	close(pages)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	id := ""
	for page := range pages {
		if id == "" {
			id = page.Run.ID
		}
		if page.Run.ID != id {
			t.Fatal("duplicate runs for concurrent intent")
		}
	}
	if count(t, s.DB, "okwhip_sourcing_search_runs") != 1 || count(t, s.DB, "okwhip_sourcing_search_audit") != 1 {
		t.Fatal("concurrent intent wrote more than once")
	}
}

func TestPostgresExactStrategyVersionAndCap(t *testing.T) {
	s, data, strategy := fixture(t)
	ctx := context.Background()
	strategy.Config.MaxCompanies = 2
	updated, err := data.UpdateStrategy(ctx, strategy.ID, 1, "Two-company cap", strategy.Config, "active", actor("strategy-cap"))
	if err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 3; index++ {
		candidate(t, data, updated, "Synthetic cap "+strings.Repeat("x", index+1), "US", "buyer", "candidate-cap-"+strings.Repeat("x", index+1))
	}
	page, err := s.Start(ctx, input(updated, 1), actor("search-cap"))
	if err != nil || page.Run.Counts.Scanned != 2 || !page.Run.SourceTruncated || page.Run.TruncationReason != "max_companies" || page.Run.ResultPages != 2 {
		t.Fatalf("cap: %#v %v", page, err)
	}
	old, err := s.Start(ctx, input(strategy, 50), actor("search-historical-strategy"))
	if err != nil || old.Run.StrategyVersion != 1 || old.Run.ScanCap != 1000 || old.Run.StrategyName != "Synthetic foodservice" || old.Run.Counts.Scanned != 3 {
		t.Fatalf("frozen strategy: %#v %v", old, err)
	}
}
