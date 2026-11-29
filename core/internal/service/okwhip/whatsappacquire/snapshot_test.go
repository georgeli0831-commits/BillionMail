package whatsappacquire

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"errors"
	"github.com/gogf/gf/v2/database/gdb"
	"sync"
	"testing"
)

func TestPostgresSnapshotPaginationIdempotencyAndRollback(t *testing.T) {
	s, data, strategy := fixture(t)
	ctx := context.Background()
	first := candidate(t, data, strategy, "Synthetic one", "US", "buyer", "candidate-one")
	candidate(t, data, strategy, "Synthetic two", "US", "buyer", "candidate-two")
	candidate(t, data, strategy, "Synthetic three", "US", "buyer", "candidate-three")
	in := input(strategy)
	page, err := s.Start(ctx, in, 1, actor("acquire-snapshot"))
	if err != nil || page.Total != 3 || len(page.Hits) != 1 || page.NextCursor == "" || page.Run.Source != "whatsapp_import_pool" || page.Run.Counts.Scanned != 3 || page.Run.BudgetUsed.LocalRows != 3 || page.Run.BudgetUsed.SearchQueries != 0 || page.Run.BudgetUsed.ModelCalls != 0 {
		t.Fatalf("start %#v %v", page, err)
	}
	if page.Run.FiltersOverridden {
		t.Fatal("unchanged filters marked override")
	}
	second, err := s.Results(ctx, page.Run.ID, page.NextCursor, 1)
	if err != nil || len(second.Hits) != 1 || second.NextCursor == "" {
		t.Fatal(second, err)
	}
	third, err := s.Results(ctx, page.Run.ID, second.NextCursor, 1)
	if err != nil || len(third.Hits) != 1 || third.Hits[0].CompanyID != first.Company.ID || third.NextCursor != "" {
		t.Fatal(third, err)
	}
	changed := first.Company.CompanyInput
	changed.Name = "Changed after snapshot"
	if _, err := data.UpdateCompany(ctx, first.Company.ID, first.Company.Version, changed, actor("candidate-changed")); err != nil {
		t.Fatal(err)
	}
	frozen, err := s.Results(ctx, page.Run.ID, second.NextCursor, 1)
	if err != nil || frozen.Hits[0].Name != "Synthetic one" {
		t.Fatal("mutable snapshot", err)
	}
	called := false
	a := actor("acquire-snapshot")
	a.AfterTx = func(context.Context, gdb.TX, any) error { called = true; return nil }
	replay, err := s.Start(ctx, in, 1, a)
	if err != nil || replay.Run.ID != page.Run.ID || !called {
		t.Fatal("replay", err)
	}
	if _, err := s.Start(ctx, in, 2, actor("acquire-snapshot")); !errors.Is(err, ErrConflict) {
		t.Fatal("limit mismatch accepted", err)
	}
	changedFilters := in
	changedFilters.ChannelFilters.Identity = "linked"
	if _, err := s.Start(ctx, changedFilters, 1, actor("acquire-snapshot")); !errors.Is(err, ErrConflict) {
		t.Fatal("channel mismatch accepted", err)
	}
	other, err := s.Start(ctx, in, 1, actor("acquire-other-run"))
	if err != nil {
		t.Fatal(err)
	}
	for _, cursor := range []string{page.NextCursor + "x", other.NextCursor} {
		if _, err := s.Results(ctx, page.Run.ID, cursor, 1); err == nil {
			t.Fatal("bad cursor accepted")
		}
	}
	run, err := s.Get(ctx, page.Run.ID)
	if err != nil || run.ID != page.Run.ID {
		t.Fatal("get", err)
	}
	before := count(t, s.DB, "okwhip_whatsapp_acquire_runs")
	fail := actor("acquire-audit-fail")
	fail.AfterTx = func(context.Context, gdb.TX, any) error { return errors.New("synthetic audit failure") }
	if p, err := s.Start(ctx, in, 1, fail); err == nil || p.Run.ID != "" {
		t.Fatal("audit failure returned run")
	}
	if count(t, s.DB, "okwhip_whatsapp_acquire_runs") != before || count(t, s.DB, "okwhip_whatsapp_acquire_audit") != before {
		t.Fatal("audit failed rollback")
	}
	for _, table := range []string{"bm_contacts", "okwhip_whatsapp_identities", "okwhip_whatsapp_tasks", "okwhip_whatsapp_drafts"} {
		if count(t, s.DB, table) != 0 {
			t.Fatal("acquisition mutated", table)
		}
	}
}
func TestPostgresConcurrentIntentAndStrategyCap(t *testing.T) {
	s, data, strategy := fixture(t)
	ctx := context.Background()
	strategy.Config.MaxCompanies = 2
	version, err := data.UpdateStrategy(ctx, strategy.ID, 1, "Two company cap", strategy.Config, "active", actor("strategy-cap"))
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"One", "Two", "Three"} {
		candidate(t, data, version, name, "US", "buyer", name+"-candidate")
		_ = i
	}
	var wg sync.WaitGroup
	pages := make(chan Page, 4)
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, e := s.Start(ctx, input(version), 1, actor("acquire-concurrent"))
			pages <- p
			errs <- e
		}()
	}
	wg.Wait()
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
		if page.Run.ID != id || page.Run.Counts.Scanned != 2 || !page.Run.SourceTruncated || page.Run.TruncationReason != "max_companies" {
			t.Fatal(page)
		}
	}
	if count(t, s.DB, "okwhip_whatsapp_acquire_runs") != 1 {
		t.Fatal("duplicate concurrent run")
	}
	old, err := s.Start(ctx, input(strategy), 50, actor("acquire-historic"))
	if err != nil || old.Run.ScanCap != 1000 || old.Run.Counts.Scanned != 3 || old.Run.StrategyVersion != 1 {
		t.Fatal(old, err)
	}
	exec(t, s.DB, `UPDATE okwhip_sourcing_strategies SET status='archived' WHERE id=?`, strategy.ID)
	if _, err := s.Start(ctx, input(strategy), 50, actor("acquire-archived")); !errors.Is(err, sourcing.ErrNotFound) {
		t.Fatal("archived strategy usable", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Start(cancelled, input(strategy), 50, actor("acquire-cancelled")); err == nil {
		t.Fatal("cancel ignored")
	}
}
