package webhook

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

type senderFunc func(*http.Request) (*http.Response, error)

func (f senderFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

type memoryDeliveryStore struct {
	row      Outbox
	result   DeliveryResult
	rollback bool
	mu       sync.Mutex
}

func (s *memoryDeliveryStore) WithDueOutbox(ctx context.Context, now time.Time, run func(context.Context, Outbox) (DeliveryResult, error)) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.result.Status == "delivered" || s.result.Status == "dead" || s.row.NextAttemptAt.After(now) {
		return false, nil
	}
	result, err := run(ctx, s.row)
	if err != nil {
		return true, err
	}
	if s.rollback {
		return true, errors.New("synthetic failed commit")
	}
	s.result = result
	s.row.Attempts = result.Attempts
	s.row.NextAttemptAt = result.NextAttemptAt
	return true, nil
}
func deliveryFixture(now *time.Time) (*deliveryWorker, *memoryDeliveryStore) {
	endpoint, _ := url.Parse("https://callback.example.invalid/event?private=query")
	store := &memoryDeliveryStore{row: Outbox{EventID: "synthetic-event-id", BodyUTF8: []byte("{\"schema\":1, \"recipient\":\"café@example.invalid\"}\n"), CreatedAt: *now, NextAttemptAt: *now}}
	worker := &deliveryWorker{store: store, cfg: Config{enabled: true, endpoint: endpoint, secret: []byte(strings.Repeat("s", 32))}, now: func() time.Time { return *now }, jitter: func(delay time.Duration) time.Duration { return delay }}
	return worker, store
}

func TestBM2DeliveryExactBodyFreshSignatureAndCrashReplay(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	worker, store := deliveryFixture(&now)
	var received [][]byte
	var headers []string
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received = append(received, body)
		headers = append(headers, r.Header.Get("X-Okwhip-Signature"))
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json; charset=utf-8" || r.Header.Get("Content-Encoding") != "" || r.Header.Get("X-Okwhip-Event-Id") != store.row.EventID {
			t.Error("request contract changed")
		}
		w.WriteHeader(204)
	}))
	defer receiver.Close()
	// Test-only HTTP adapter; production always constructs guarded HTTPS.
	worker.cfg.endpoint, _ = url.Parse(receiver.URL)
	worker.sender = receiver.Client()
	store.rollback = true
	if _, err := worker.deliverNext(context.Background()); err == nil {
		t.Fatal("commit failure hidden")
	}
	now = now.Add(5 * time.Second)
	store.rollback = false
	if _, err := worker.deliverNext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(received) != 2 || string(received[0]) != string(store.row.BodyUTF8) || string(received[1]) != string(store.row.BodyUTF8) {
		t.Fatal("body changed after retry")
	}
	if headers[0] == headers[1] || headers[1] != signature(worker.cfg.secret, store.row.BodyUTF8, now.Unix()) {
		t.Fatal("retry timestamp not fresh")
	}
	if store.result.Status != "delivered" || store.result.Attempts != 1 || store.result.DeliveredAt == nil {
		t.Fatalf("result %+v", store.result)
	}
}

type noReadBody struct {
	closed bool
	t      *testing.T
}

func (b *noReadBody) Read([]byte) (int, error) { b.t.Fatal("body read"); return 0, io.EOF }
func (b *noReadBody) Close() error             { b.closed = true; return nil }

func TestBM2DeliveryStatusRetriesExpiryAndSafeErrors(t *testing.T) {
	for _, status := range []int{200, 202, 204, 299, 300, 307, 400, 500} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			now := time.Unix(1700000000, 0).UTC()
			worker, store := deliveryFixture(&now)
			body := &noReadBody{t: t}
			worker.sender = senderFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: status, Body: body}, nil
			})
			_, err := worker.deliverNext(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			want := "pending"
			if status >= 200 && status < 300 {
				want = "delivered"
			}
			if store.result.Status != want || !body.closed {
				t.Fatalf("result %+v", store.result)
			}
			if want == "pending" && store.result.NextAttemptAt.Sub(now) != time.Minute {
				t.Fatal("first retry")
			}
		})
	}
	now := time.Unix(1700000000, 0).UTC()
	worker, store := deliveryFixture(&now)
	calls := 0
	worker.sender = senderFunc(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, errors.New("secret body https://callback.invalid/?token=leak")
	})
	for _, delay := range []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute, 32 * time.Minute, time.Hour, time.Hour} {
		_, err := worker.deliverNext(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if store.result.NextAttemptAt.Sub(now) != delay || store.result.LastError != "request failed" {
			t.Fatalf("attempt %d %+v", calls, store.result)
		}
		now = store.result.NextAttemptAt
	}
	now = store.row.CreatedAt.Add(24*time.Hour - time.Second)
	store.row.NextAttemptAt = now
	_, _ = worker.deliverNext(context.Background())
	if !store.result.NextAttemptAt.Equal(store.row.CreatedAt.Add(24 * time.Hour)) {
		t.Fatal("retry beyond deadline")
	}
	now = store.result.NextAttemptAt
	before := calls
	_, _ = worker.deliverNext(context.Background())
	if store.result.Status != "dead" || calls != before {
		t.Fatal("expired attempted network")
	}
}

func TestBM2DeliveryCancellationRollsBackAndJitterBounded(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	worker, store := deliveryFixture(&now)
	ctx, cancel := context.WithCancel(context.Background())
	worker.sender = senderFunc(func(r *http.Request) (*http.Response, error) { cancel(); return nil, r.Context().Err() })
	if _, err := worker.deliverNext(ctx); !errors.Is(err, context.Canceled) || store.row.Attempts != 0 {
		t.Fatal("shutdown committed attempt")
	}
	for _, base := range []time.Duration{time.Minute, 32 * time.Minute, time.Hour} {
		for i := 0; i < 100; i++ {
			got := boundedJitter(base)
			if got < base*9/10 || got > base*11/10 || got > time.Hour {
				t.Fatal(got)
			}
		}
	}
	if retryDelay(1000000) != time.Hour {
		t.Fatal("unbounded exponent")
	}
}

func TestBM2DeliveryHTTPTimeoutPersistsRetry(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	worker, store := deliveryFixture(&now)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	worker.sender = senderFunc(func(r *http.Request) (*http.Response, error) {
		deadline, ok := r.Context().Deadline()
		if !ok || time.Until(deadline) > postTimeout {
			t.Fatal("POST not bounded")
		}
		return nil, context.DeadlineExceeded
	})
	if _, err := worker.deliverNext(ctx); err != nil {
		t.Fatal(err)
	}
	if store.result.Status != "pending" || store.result.Attempts != 1 || store.result.LastError != "request timeout" || store.result.NextAttemptAt.Sub(now) != time.Minute {
		t.Fatalf("timeout lost: %+v", store.result)
	}
}
