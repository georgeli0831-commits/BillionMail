package webhook

import (
	"context"
	"testing"
	"time"
)

// Nil DB/TX makes any accidental BM2 query or transaction fail immediately.
func TestBM2DisabledStoreDoesNoDatabaseWork(t *testing.T) {
	for _, flag := range []string{"", "false", "TRUE", "1"} {
		t.Run("flag="+flag, func(t *testing.T) {
			t.Setenv(enabledEnv, flag)
			ctx, now, s := context.Background(), time.Now(), NewStore(nil)
			if err := s.CaptureLogBatch(ctx, []DeliveryObservation{sampleObservation("q", "sent", now)}, []MessageMapping{{QueueID: "q", MessageID: "m"}}); err != nil {
				t.Fatal(err)
			}
			if err := SnapshotAPIRefTx(ctx, nil, APIRef{}); err != nil {
				t.Fatal(err)
			}
			if err := SnapshotAPIRefsTx(ctx, nil, []APIRef{{}}); err != nil {
				t.Fatal(err)
			}
			if err := SnapshotAPIDeletionTx(ctx, nil, 1); err != nil {
				t.Fatal(err)
			}
			if err := CaptureUnsubscribeTx(ctx, nil, 1, 1, 0, now); err != nil {
				t.Fatal(err)
			}
			if err := s.ReconcileAPIRefs(ctx); err != nil {
				t.Fatal(err)
			}
			if count, err := s.ResolveBatch(ctx, now, 10); err != nil || count != 0 {
				t.Fatalf("resolve=%d %v", count, err)
			}
			called := false
			if found, err := s.WithDueOutbox(ctx, now, func(context.Context, Outbox) (DeliveryResult, error) {
				called = true
				return DeliveryResult{}, nil
			}); err != nil || found || called {
				t.Fatalf("delivery called=%v found=%v err=%v", called, found, err)
			}
			if count, err := s.Cleanup(ctx, now, 10); err != nil || count != 0 {
				t.Fatalf("cleanup=%d %v", count, err)
			}
			if metrics, err := s.Metrics(ctx); err != nil || metrics != (Metrics{}) {
				t.Fatalf("metrics=%+v %v", metrics, err)
			}
		})
	}
}
