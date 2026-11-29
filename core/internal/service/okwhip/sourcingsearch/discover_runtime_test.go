package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/authz"
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDiscoveryPostgresConcurrentReservationIsOneJob(t *testing.T) {
	f := newDiscoveryFixture(t)
	var wg sync.WaitGroup
	ids, errs := make(chan string, 6), make(chan error, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			run, err := f.store.discover(context.Background(), f.input(), f.p, actor("discovery-concurrent-intent"), f.deps)
			ids <- run.ID
			errs <- err
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	first := ""
	for id := range ids {
		if first == "" {
			first = id
		}
		if id == "" || first != id {
			t.Fatal("concurrent retries reserved duplicate operations")
		}
	}
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if count(t, f.store.DB, "okwhip_sourcing_discovery_audit") != 1 || f.calls.Load() != 0 {
		t.Fatal("concurrent queue performed provider I/O")
	}
}

func TestDiscoveryPostgresRevocationAndRightsDiscardResults(t *testing.T) {
	for _, mode := range []string{"revoke_before", "revoke_during", "rights_during"} {
		t.Run(mode, func(t *testing.T) {
			f := newDiscoveryFixture(t)
			original := f.deps.search
			f.deps.search = func(ctx context.Context, q BraveQuery) (BravePage, error) {
				page, err := original(ctx, q)
				if mode == "revoke_during" {
					f.active.Store(false)
				}
				if mode == "rights_during" {
					f.rights.Store(false)
				}
				return page, err
			}
			run := f.start(t, "discovery-permission-gate")
			if mode == "revoke_before" {
				f.active.Store(false)
			}
			f.runtime(t)
			finished := f.wait(t, run.ID, "failed")
			code := "FORBIDDEN"
			if mode == "rights_during" {
				code = "STORAGE_RIGHTS_REQUIRED"
			}
			if len(finished.Results) != 0 || finished.ErrorCode != code {
				t.Fatalf("revoked data stored as result: %#v", finished)
			}
			if mode == "revoke_before" && (f.calls.Load() != 0 || finished.RequestsUsed != 0 || finished.ChargeUncertain) {
				t.Fatal("revocation before step reached provider")
			}
			if mode != "revoke_before" && (f.calls.Load() != 1 || finished.RequestsUsed != 1 || !finished.ChargeUncertain) {
				t.Fatal("revocation after request lost possible charge")
			}
			if _, err := f.store.getDiscoveryAuthorized(context.Background(), run.ID, f.p, f.deps); err == nil {
				t.Fatal("revoked permission/rights still read result")
			}
		})
	}
}

func TestDiscoveryPostgresFailureAndCancellationDoNotRepeat(t *testing.T) {
	f := newDiscoveryFixture(t)
	f.deps.search = func(context.Context, BraveQuery) (BravePage, error) {
		f.calls.Add(1)
		return BravePage{RequestsUsed: 1}, ErrProviderRateLimited
	}
	run := f.start(t, "discovery-rate-limited")
	runtime := f.runtime(t)
	failed := f.wait(t, run.ID, "failed")
	if failed.ErrorCode != "PROVIDER_RATE_LIMITED" || !failed.ChargeUncertain || f.calls.Load() != 1 {
		t.Fatal("failed request was not safely accounted")
	}
	if again := f.start(t, "discovery-rate-limited"); again.ID != run.ID || again.Status != "failed" || f.calls.Load() != 1 {
		t.Fatal("retry automatically repeated failed provider call")
	}
	if err := runtime.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	f.deps.search = func(ctx context.Context, _ BraveQuery) (BravePage, error) {
		f.calls.Add(1)
		close(started)
		<-ctx.Done()
		return BravePage{RequestsUsed: 1}, ctx.Err()
	}
	cancelled := f.start(t, "discovery-cancel-running")
	runtime = f.runtime(t)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("synthetic provider did not start")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := runtime.Stop(ctx); err != nil {
		t.Fatal("runtime cancellation did not abort provider context")
	}
	finished := f.wait(t, cancelled.ID, "interrupted")
	if !finished.ChargeUncertain || finished.RequestsUsed != 1 || len(finished.Results) != 0 {
		t.Fatal("cancelled provider result or possible charge was mishandled")
	}
}

func TestDiscoveryPostgresCrashLeaseNeverAutomaticallyResends(t *testing.T) {
	f := newDiscoveryFixture(t)
	run := f.start(t, "discovery-crash-intent")
	job, err := f.store.claimDiscovery(context.Background())
	if err != nil || job == nil {
		t.Fatal(err)
	}
	if err := f.store.markDiscoveryAttempt(context.Background(), *job, f.deps); err != nil {
		t.Fatal(err)
	}
	exec(t, f.store.DB, `UPDATE okwhip_sourcing_discovery_runs SET lease_until=? WHERE id=?`, time.Now().Unix()-1, run.ID)
	f.runtime(t)
	interrupted := f.wait(t, run.ID, "interrupted")
	if !interrupted.ChargeUncertain || interrupted.RequestsUsed != 1 || f.calls.Load() != 0 {
		t.Fatal("crashed attempt was reissued or possible charge forgotten")
	}
	if err := f.store.finishDiscovery(context.Background(), *job, BravePage{}, "", f.deps); !errors.Is(err, ErrConflict) {
		t.Fatal("expired worker overwrote interrupted operation")
	}
}

func TestDiscoveryPostgresMultipleRuntimesStillOneActiveRequest(t *testing.T) {
	f := newDiscoveryFixture(t)
	first := f.start(t, "discovery-runtime-one")
	second := f.start(t, "discovery-runtime-two")
	entered, release := make(chan struct{}, 2), make(chan struct{})
	var active, maxActive atomic.Int32
	f.deps.search = func(ctx context.Context, _ BraveQuery) (BravePage, error) {
		n := active.Add(1)
		if n > maxActive.Load() {
			maxActive.Store(n)
		}
		defer active.Add(-1)
		f.calls.Add(1)
		entered <- struct{}{}
		select {
		case <-release:
			return BravePage{Results: []BraveResult{}, RequestsUsed: 1}, nil
		case <-ctx.Done():
			return BravePage{RequestsUsed: 1}, ctx.Err()
		}
	}
	f.runtime(t)
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("first provider request did not start")
	}
	f.runtime(t)
	job, err := f.store.claimDiscovery(context.Background())
	if err != nil || job != nil {
		t.Fatal("another claim bypassed database concurrency limit")
	}
	close(release)
	f.wait(t, first.ID, "completed")
	f.wait(t, second.ID, "completed")
	if f.calls.Load() != 2 || maxActive.Load() != 1 {
		t.Fatal("multiple runtimes performed concurrent external requests")
	}
}

func TestDiscoveryPostgresRealRoleRevocation(t *testing.T) {
	f := newDiscoveryFixture(t)
	exec(t, f.store.DB, `CREATE TABLE account(account_id BIGINT PRIMARY KEY,status INT)`)
	exec(t, f.store.DB, `CREATE TABLE role(role_id BIGINT PRIMARY KEY,role_name TEXT,status INT)`)
	exec(t, f.store.DB, `CREATE TABLE account_role(account_id BIGINT,role_id BIGINT)`)
	exec(t, f.store.DB, `INSERT INTO account VALUES(1,1)`)
	exec(t, f.store.DB, `INSERT INTO role VALUES(1,'admin',1)`)
	exec(t, f.store.DB, `INSERT INTO account_role VALUES(1,1)`)
	f.deps.authorize = func(ctx context.Context, p authz.Principal, action authz.Action) error {
		return authz.Authorize(ctx, f.store.DB, p, action)
	}
	run := f.start(t, "discovery-real-role")
	exec(t, f.store.DB, `UPDATE account SET status=0 WHERE account_id=1`)
	f.runtime(t)
	finished := f.wait(t, run.ID, "failed")
	if f.calls.Load() != 0 || finished.ErrorCode != "FORBIDDEN" {
		t.Fatal("inactive account still made a provider request")
	}
	if _, err := f.store.getDiscoveryAuthorized(context.Background(), run.ID, f.p, f.deps); !errors.Is(err, authz.ErrActionDenied) {
		t.Fatal("inactive account read historic discovery")
	}
}
