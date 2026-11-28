package webhook

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/gogf/gf/v2/frame/g"
)

type runtimeStore interface {
	deliveryStore
	ReconcileAPIRefs(context.Context) error
	ResolveBatch(context.Context, time.Time, int) (int, error)
	Cleanup(context.Context, time.Time, int) (int64, error)
}

// Runtime owns two delivery loops and one serial maintenance loop: at most three
// BM2 database connections per process, including locks held during HTTP.
type Runtime struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// Start is called only after InitDatabase has succeeded. No transport factory,
// database method or goroutine is touched when configuration is disabled.
func Start(ctx context.Context, cfg Config, store *Store) (*Runtime, error) {
	return startRuntime(ctx, cfg, store, func() httpSender { return newSender(cfg) }, time.Now,
		func(message string) { g.Log().Error(ctx, message) })
}

func startRuntime(ctx context.Context, cfg Config, store runtimeStore, factory func() httpSender, now func() time.Time, report func(string)) (*Runtime, error) {
	if !cfg.enabled {
		return &Runtime{}, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if store == nil || cfg.endpoint == nil || len(cfg.secret) < 32 {
		return nil, errors.New("BM2: runtime configuration invalid")
	}
	startupCtx, cancelStartup := context.WithTimeout(ctx, 10*time.Second)
	err := store.ReconcileAPIRefs(startupCtx)
	cancelStartup()
	if err != nil {
		return nil, errors.New("BM2: reference reconciliation failed")
	}
	sender := factory()
	worker := &deliveryWorker{store: store, sender: sender, cfg: cfg, now: now, jitter: boundedJitter}
	workCtx, cancel := context.WithCancel(ctx)
	runtime := &Runtime{cancel: cancel, done: make(chan struct{})}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for workCtx.Err() == nil {
				attemptCtx, stop := context.WithTimeout(workCtx, 15*time.Second)
				worked, err := worker.deliverNext(attemptCtx)
				stop()
				if err != nil && workCtx.Err() == nil {
					report("BM2: delivery transaction failed")
				}
				if !worked || err != nil {
					if !pause(workCtx, time.Second) {
						return
					}
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		nextCleanup := now()
		for workCtx.Err() == nil {
			batchCtx, stop := context.WithTimeout(workCtx, 10*time.Second)
			_, err := store.ResolveBatch(batchCtx, now().UTC(), 50)
			stop()
			if err != nil && workCtx.Err() == nil {
				report("BM2: source resolution failed")
			}
			if !now().Before(nextCleanup) {
				cleanupCtx, stop := context.WithTimeout(workCtx, 10*time.Second)
				_, err = store.Cleanup(cleanupCtx, now().UTC(), 100)
				stop()
				if err != nil && workCtx.Err() == nil {
					report("BM2: cleanup failed")
				}
				nextCleanup = now().Add(time.Hour)
			}
			if !pause(workCtx, time.Second) {
				return
			}
		}
	}()
	go func() { wg.Wait(); close(runtime.done) }()
	return runtime, nil
}

func pause(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// Stop cancels HTTP/DB work and bounds shutdown even if a dependency misbehaves.
func (r *Runtime) Stop(ctx context.Context) error {
	if r == nil || r.cancel == nil {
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
