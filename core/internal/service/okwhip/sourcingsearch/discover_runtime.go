package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/customerbatch"
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

type DiscoveryRuntime struct {
	cancel context.CancelFunc
	done   chan struct{}
}

type discoveryJob struct {
	Run       DiscoveryRun
	Principal authz.Principal
	WorkerID  string
}

// A committed queue reservation is the API write. The worker never repeats an
// interrupted attempt, because provider timeouts cannot establish no charge.
func StartDiscoveryRuntime(ctx context.Context, store *Store) (*DiscoveryRuntime, error) {
	return startDiscoveryRuntime(ctx, store, store.discoveryDependencies())
}

func startDiscoveryRuntime(ctx context.Context, store *Store, deps discoveryDependencies) (*DiscoveryRuntime, error) {
	if err := store.ready(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	runtime := &DiscoveryRuntime{cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(runtime.done)
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			if ctx.Err() != nil {
				return
			}
			job, err := store.claimDiscovery(ctx)
			if err == nil && job != nil {
				store.executeDiscovery(ctx, *job, deps)
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return runtime, nil
}

func (r *DiscoveryRuntime) Stop(ctx context.Context) error {
	if r == nil {
		return nil
	}
	r.cancel()
	select {
	case <-r.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Store) claimDiscovery(ctx context.Context) (*discoveryJob, error) {
	var job *discoveryJob
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		// Serializing claims also bounds concurrency across multiple runtimes.
		if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(?)`, discoveryLockID); err != nil {
			return err
		}
		now := time.Now().Unix()
		expired, err := tx.GetAll(`SELECT * FROM okwhip_sourcing_discovery_runs WHERE status='running' AND lease_until<=? ORDER BY created_at LIMIT 100 FOR UPDATE`, now)
		if err != nil {
			return err
		}
		for _, row := range expired {
			run, err := discoveryFromRow(row)
			if err != nil {
				return err
			}
			run.Status, run.ErrorCode, run.ChargeUncertain = "interrupted", "WORKER_INTERRUPTED", run.RequestsUsed > 0
			if err := writeDiscovery(tx, run, 0); err != nil {
				return err
			}
		}
		active, err := tx.GetCount(`SELECT COUNT(*) FROM okwhip_sourcing_discovery_runs WHERE status='running' AND lease_until>?`, now)
		if err != nil || active > 0 {
			return err
		}
		row, err := tx.GetOne(`SELECT * FROM okwhip_sourcing_discovery_runs WHERE status='queued' ORDER BY created_at,id LIMIT 1 FOR UPDATE SKIP LOCKED`)
		if err != nil || row.IsEmpty() {
			return err
		}
		run, err := discoveryFromRow(row)
		if err != nil {
			return err
		}
		workerID, err := randomHex(16)
		if err != nil {
			return err
		}
		var p authz.Principal
		if json.Unmarshal(row["principal"].Bytes(), &p) != nil {
			return ErrDiscoveryUnavailable
		}
		run.Status = "running"
		if err := writeDiscovery(tx, run, now+30); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE okwhip_sourcing_discovery_runs SET worker_id=? WHERE id=?`, workerID, run.ID); err != nil {
			return err
		}
		job = &discoveryJob{Run: run, Principal: p, WorkerID: workerID}
		return nil
	})
	return job, err
}

func writeDiscovery(tx gdb.TX, run DiscoveryRun, lease int64) error {
	run.Version++
	run.UpdatedAt = time.Now().Unix()
	_, err := tx.Exec(`UPDATE okwhip_sourcing_discovery_runs SET status=?,version=?,data=CAST(? AS JSONB),lease_until=?,updated_at=? WHERE id=?`, run.Status, run.Version, encoded(run), lease, run.UpdatedAt, run.ID)
	if err != nil {
		return err
	}
	failed := 0
	if run.Status == "failed" || run.Status == "interrupted" {
		failed = 1
	}
	return customerbatch.UpdateTx(tx, "discovery", run.ID, run.Status, customerbatch.Counts{Results: len(run.Results), Failed: failed})
}

func (s *Store) executeDiscovery(ctx context.Context, job discoveryJob, deps discoveryDependencies) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	code := ""
	page := BravePage{Results: []BraveResult{}}
	if err := deps.authorize(ctx, job.Principal, discoveryStartAction); err != nil {
		code = "FORBIDDEN"
	} else if err := discoveryConfigured(deps.status()); err != nil {
		code = discoveryErrorCode(err)
	} else if err := s.markDiscoveryAttempt(ctx, job, deps); err != nil {
		code = discoveryErrorCode(err)
	} else {
		var err error
		page, err = deps.search(ctx, job.Run.ProviderQuery)
		if err != nil {
			code = discoveryErrorCode(err)
		}
	}
	if code == "" {
		if err := deps.authorize(ctx, job.Principal, discoveryStartAction); err != nil {
			code = "FORBIDDEN"
		} else if err := discoveryConfigured(deps.status()); err != nil {
			code = discoveryErrorCode(err)
		}
	}
	// Request cancellation must abort I/O but still leave a bounded durable
	// terminal record. No raw error or result is logged on this path.
	finishCtx, finishCancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer finishCancel()
	_ = s.finishDiscovery(finishCtx, job, page, code, deps)
}

func discoveryErrorCode(err error) string {
	switch {
	case errors.Is(err, ErrNotConfigured):
		return "NOT_CONFIGURED"
	case errors.Is(err, ErrStorageRightsRequired):
		return "STORAGE_RIGHTS_REQUIRED"
	case errors.Is(err, ErrProviderRateLimited):
		return "PROVIDER_RATE_LIMITED"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "INTERRUPTED"
	case errors.Is(err, authz.ErrActionDenied):
		return "FORBIDDEN"
	default:
		return "PROVIDER_UNAVAILABLE"
	}
}
