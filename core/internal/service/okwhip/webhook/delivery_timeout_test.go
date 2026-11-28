package webhook

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestBM2DeliveryRealHTTPTimeoutCommitsPostgresRetry(t *testing.T) {
	store, _ := storeFixture(t)
	now := time.Now().UTC()
	insertDeliveryFixture(t, store, now)
	release := make(chan struct{})
	var requests atomic.Int64
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		// Intentionally send no response headers. The real request's 10s child
		// deadline must expire while the transaction retains time to commit.
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer receiver.Close()
	worker := pgDeliveryWorker(store, &now, receiver)
	started := time.Now()
	worked, err := worker.deliverNext(context.Background())
	close(release)
	if err != nil || !worked {
		t.Fatalf("HTTP timeout rolled back: worked=%v err=%v", worked, err)
	}
	if elapsed := time.Since(started); elapsed < 9*time.Second || elapsed > 13*time.Second {
		t.Fatalf("POST timeout elapsed %s", elapsed)
	}
	row, err := store.DB.GetOne(context.Background(), `SELECT status,attempts,last_error,next_attempt_at FROM okwhip_webhook_outbox`)
	if err != nil || requests.Load() != 1 || row["status"].String() != "pending" || row["attempts"].Int() != 1 || row["last_error"].String() != "request timeout" || row["next_attempt_at"].Time().Sub(now).Round(time.Second) != time.Minute {
		t.Fatalf("retry not persisted after actual timeout: row=%v requests=%d err=%v", row, requests.Load(), err)
	}
}
