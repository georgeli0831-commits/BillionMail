package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

type discoveryFixture struct {
	store    *Store
	strategy sourcing.Strategy
	p        authz.Principal
	deps     discoveryDependencies
	active   atomic.Bool
	rights   atomic.Bool
	calls    atomic.Int32
}

func newDiscoveryFixture(t *testing.T) *discoveryFixture {
	t.Helper()
	store, data, strategy := fixture(t)
	for repeat := 0; repeat < 2; repeat++ {
		for _, sql := range DiscoverySchemaStatements() {
			exec(t, store.DB, sql)
		}
	}
	strategy.Config.AllowedSources = []string{"web", "manual"}
	strategy.Config.MaxQueries = 1
	strategy, err := data.UpdateStrategy(context.Background(), strategy.ID, strategy.Version, strategy.Name, strategy.Config, "active", actor("discovery-strategy-web"))
	if err != nil {
		t.Fatal(err)
	}
	f := &discoveryFixture{store: store, strategy: strategy, p: authz.Principal{Channel: "ui", AccountID: 1}}
	f.active.Store(true)
	f.rights.Store(true)
	f.deps = discoveryDependencies{
		status: func() BraveStatus {
			return BraveStatus{Provider: "brave", Enabled: true, Configured: true, StorageRightsConfirmed: f.rights.Load()}
		},
		authorize: func(context.Context, authz.Principal, authz.Action) error {
			if !f.active.Load() {
				return authz.ErrActionDenied
			}
			return nil
		},
		search: func(context.Context, BraveQuery) (BravePage, error) {
			f.calls.Add(1)
			next := 1
			return BravePage{Results: []BraveResult{{URL: "https://synthetic.example.invalid/", Title: "Synthetic public listing", Description: "Unverified source description"}}, RequestsUsed: 1, MoreResultsAvailable: true, NextOffset: &next}, nil
		},
	}
	return f
}

func (f *discoveryFixture) input() DiscoveryInput {
	return DiscoveryInput{StrategyID: f.strategy.ID, StrategyVersion: f.strategy.Version, Filters: filters(), Query: "synthetic foodservice distributor", Count: 20, SearchLang: "en", UILang: "en-US"}
}

func (f *discoveryFixture) start(t *testing.T, key string) DiscoveryRun {
	t.Helper()
	run, err := f.store.discover(context.Background(), f.input(), f.p, actor(key), f.deps)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func (f *discoveryFixture) runtime(t *testing.T) *DiscoveryRuntime {
	t.Helper()
	runtime, err := startDiscoveryRuntime(context.Background(), f.store, f.deps)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := runtime.Stop(ctx); err != nil {
			t.Error(err)
		}
	})
	return runtime
}

func (f *discoveryFixture) wait(t *testing.T, id, status string) DiscoveryRun {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		run, err := f.store.getDiscovery(context.Background(), id)
		if err == nil && run.Status == status {
			return run
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("discovery did not reach expected state")
	return DiscoveryRun{}
}

func TestDiscoveryQuerySupportsProviderHintsOnly(t *testing.T) {
	input := DiscoveryInput{Filters: filters(), Query: "foodservice cream", Count: 20, SearchLang: "en", UILang: "en-US"}
	input.Filters.Countries = []string{"us"}
	input.Filters.IncludeAll = []sourcing.Keyword{{Term: "cream", Match: "fuzzy"}}
	input.Filters.CompanyTypes = []string{"foodservice_supplier"}
	input.Filters.Purchase.From = "2026-01-01"
	input.Filters.Purchase.MinShipments = 2
	q, applied, unsupported := discoveryQuery(input)
	if q.Country != "US" || q.Query != input.Query || q.Freshness != "" || !containsSource(applied, "provider.country_hint") || containsSource(applied, "company_types") {
		t.Fatalf("provider query changed intent: %#v %v", q, applied)
	}
	for _, field := range []string{"countries", "include_all", "company_types", "purchase.from", "purchase.min_shipments_in_window"} {
		if !containsSource(unsupported, field) {
			t.Fatalf("public search pretended to support %s", field)
		}
	}
	input.Filters.Countries = []string{"US", "CA"}
	q, _, unsupported = discoveryQuery(input)
	if q.Country != "" || !containsSource(unsupported, "countries") {
		t.Fatal("multiple countries silently collapsed")
	}
}

func TestDiscoveryPostgresQueuedAuditRollbackAndConfiguration(t *testing.T) {
	f := newDiscoveryFixture(t)
	ctx := context.Background()
	f.rights.Store(false)
	if _, err := f.store.discover(ctx, f.input(), f.p, actor("discovery-no-rights"), f.deps); !errors.Is(err, ErrStorageRightsRequired) {
		t.Fatal(err)
	}
	if count(t, f.store.DB, "okwhip_sourcing_discovery_runs") != 0 || f.calls.Load() != 0 {
		t.Fatal("unconfirmed rights persisted a run or called provider")
	}
	f.rights.Store(true)
	failing := actor("discovery-audit-failure")
	failing.AfterTx = func(context.Context, gdb.TX, any) error { return errors.New("synthetic audit failure") }
	if _, err := f.store.discover(ctx, f.input(), f.p, failing, f.deps); err == nil {
		t.Fatal("failed audit accepted queued job")
	}
	if count(t, f.store.DB, "okwhip_sourcing_discovery_runs") != 0 || count(t, f.store.DB, "okwhip_sourcing_discovery_audit") != 0 {
		t.Fatal("audit failure did not roll back reservation")
	}
	input := f.input()
	input.Count, input.Offset = 21, 10
	if _, err := f.store.discover(ctx, input, f.p, actor("discovery-bad-bounds"), f.deps); err == nil {
		t.Fatal("out-of-bounds request queued")
	}
	input = f.input()
	input.Filters.SchemaVersion = 999
	if _, err := f.store.discover(ctx, input, f.p, actor("discovery-bad-filter"), f.deps); err == nil {
		t.Fatal("noncanonical filters queued")
	}
	if count(t, f.store.DB, "okwhip_sourcing_discovery_runs") != 0 || f.calls.Load() != 0 {
		t.Fatal("invalid input reached storage/provider")
	}
}

func TestDiscoveryPostgresExecutionAndReplayNeverCallTwice(t *testing.T) {
	f := newDiscoveryFixture(t)
	run := f.start(t, "discovery-execute-once")
	if run.Status != "queued" || run.RequestsReserved != 1 || run.RequestsUsed != 0 || len(run.Results) != 0 || f.calls.Load() != 0 {
		t.Fatal("queue response falsely claimed a completed search")
	}
	f.runtime(t)
	finished := f.wait(t, run.ID, "completed")
	if len(finished.Results) != 1 || finished.RequestsUsed != 1 || finished.ChargeUncertain || finished.NextOffset == nil || finished.Version < 3 {
		t.Fatalf("missing durable provider result: %#v", finished)
	}
	var audited atomic.Int32
	a := actor("discovery-execute-once")
	a.AfterTx = func(_ context.Context, _ gdb.TX, result any) error {
		if result.(DiscoveryRun).ID != run.ID {
			t.Error("replay audit did not receive operation")
		}
		audited.Add(1)
		return nil
	}
	replayed, err := f.store.discover(context.Background(), f.input(), f.p, a, f.deps)
	if err != nil || replayed.Status != "completed" || audited.Load() != 1 || f.calls.Load() != 1 || count(t, f.store.DB, "okwhip_sourcing_discovery_runs") != 1 {
		t.Fatalf("replay re-executed search: %#v %v", replayed, err)
	}
	changed := f.input()
	changed.Query += " changed"
	if _, err := f.store.discover(context.Background(), changed, f.p, a, f.deps); !errors.Is(err, ErrConflict) {
		t.Fatal("different query reused charged intent")
	}
	for _, table := range []string{"okwhip_sourcing_companies", "bm_contacts"} {
		if count(t, f.store.DB, table) != 0 {
			t.Fatal("provider discovery automatically created contact/company")
		}
	}
	f.rights.Store(false)
	if _, err := f.store.getDiscoveryAuthorized(context.Background(), run.ID, f.p, f.deps); !errors.Is(err, ErrStorageRightsRequired) {
		t.Fatal("historic search exposed after rights withdrawal")
	}
	if strings.Contains(encoded(finished), "synthetic-brave-key") {
		t.Fatal("secret leaked into result")
	}
}
