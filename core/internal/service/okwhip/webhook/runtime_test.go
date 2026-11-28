package webhook

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type runtimeFixture struct {
	calls        atomic.Int64
	reconcileErr error
	started      chan struct{}
}

func (s *runtimeFixture) ReconcileAPIRefs(context.Context) error {
	s.calls.Add(1)
	return s.reconcileErr
}
func (s *runtimeFixture) ResolveBatch(ctx context.Context, _ time.Time, limit int) (int, error) {
	s.calls.Add(1)
	if limit != 50 {
		panic("unbounded resolver")
	}
	return 0, nil
}
func (s *runtimeFixture) Cleanup(ctx context.Context, _ time.Time, limit int) (int64, error) {
	s.calls.Add(1)
	if limit != 100 {
		panic("unbounded cleanup")
	}
	return 0, nil
}
func (s *runtimeFixture) WithDueOutbox(ctx context.Context, _ time.Time, _ func(context.Context, Outbox) (DeliveryResult, error)) (bool, error) {
	s.calls.Add(1)
	select {
	case s.started <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return false, ctx.Err()
}

func TestBM2RuntimeOffNoFactoryDBOrWorkers(t *testing.T) {
	store := &runtimeFixture{}
	factories := 0
	runtime, err := startRuntime(context.Background(), Config{}, store, func() httpSender { factories++; return nil }, time.Now, func(string) { t.Error("off report") })
	if err != nil || factories != 0 || store.calls.Load() != 0 {
		t.Fatal("off work")
	}
	if err = runtime.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestBM2RuntimeReconcileFailureAndBoundedShutdown(t *testing.T) {
	now := time.Now()
	worker, _ := deliveryFixture(&now)
	cfg := worker.cfg
	store := &runtimeFixture{reconcileErr: errors.New("secret payload database query"), started: make(chan struct{}, 2)}
	factory := func() httpSender { return senderFunc(nil) }
	_, err := startRuntime(context.Background(), cfg, store, factory, time.Now, func(string) {})
	if err == nil || strings.Contains(err.Error(), "secret") || store.calls.Load() != 1 {
		t.Fatal("reconcile failure started workers/leaked data")
	}
	store.reconcileErr = nil
	runtime, err := startRuntime(context.Background(), cfg, store, factory, time.Now, func(message string) {
		if strings.Contains(message, "payload") {
			t.Error("unsafe worker error")
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		select {
		case <-store.started:
		case <-time.After(time.Second):
			t.Fatal("workers missing")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err = runtime.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	after := store.calls.Load()
	time.Sleep(10 * time.Millisecond)
	if after != store.calls.Load() {
		t.Fatal("workers survived shutdown")
	}
}
