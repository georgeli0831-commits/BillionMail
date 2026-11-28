package webhook

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func insertDeliveryFixture(t *testing.T, store *Store, now time.Time) []byte {
	t.Helper()
	body := []byte("{\"schema\":1, \"recipient\":\"café@example.invalid\"}\n")
	mustExec(t, store.DB, `INSERT INTO okwhip_webhook_outbox(event_id,dedupe_key,type,payload,body_utf8,created_at,next_attempt_at) VALUES('a9f340f9-6273-4e75-8a5a-680d3d94a445','synthetic-delivery','sent',CAST(? AS jsonb),convert_to(?,'UTF8'),?,?)`, string(body), string(body), now, now)
	return body
}

func pgDeliveryWorker(store deliveryStore, now *time.Time, receiver *httptest.Server) *deliveryWorker {
	endpoint, _ := url.Parse(receiver.URL)
	return &deliveryWorker{store: store, cfg: Config{enabled: true, endpoint: endpoint, secret: []byte(strings.Repeat("s", 32))}, sender: receiver.Client(), now: func() time.Time { return *now }, jitter: func(delay time.Duration) time.Duration { return delay }}
}

func TestBM2DeliveryTwoPostgresWorkersOneRequest(t *testing.T) {
	first, second := storeFixture(t)
	now := time.Now().UTC()
	body := insertDeliveryFixture(t, first, now)
	started, release := make(chan struct{}, 1), make(chan struct{})
	var requests atomic.Int64
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		got, _ := io.ReadAll(r.Body)
		if string(got) != string(body) {
			t.Error("PG bytea changed bytes")
		}
		if r.Header.Get("X-Okwhip-Signature") != signature([]byte(strings.Repeat("s", 32)), body, now.Unix()) {
			t.Error("signature changed")
		}
		started <- struct{}{}
		<-release
		w.WriteHeader(204)
	}))
	defer receiver.Close()
	done := make(chan error, 1)
	go func() {
		_, err := pgDeliveryWorker(first, &now, receiver).deliverNext(context.Background())
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("first worker missing")
	}
	worked, err := pgDeliveryWorker(second, &now, receiver).deliverNext(context.Background())
	close(release)
	if err != nil || worked {
		t.Fatalf("second claimed locked row: %v %v", worked, err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	row, err := first.DB.GetOne(context.Background(), `SELECT status,attempts FROM okwhip_webhook_outbox`)
	if err != nil || requests.Load() != 1 || row["status"].String() != "delivered" || row["attempts"].Int() != 1 {
		t.Fatalf("requests %d row %v err %v", requests.Load(), row, err)
	}
}

type rollbackDeliveryStore struct{ *Store }

func (s rollbackDeliveryStore) WithDueOutbox(ctx context.Context, now time.Time, run func(context.Context, Outbox) (DeliveryResult, error)) (bool, error) {
	return s.Store.WithDueOutbox(ctx, now, func(ctx context.Context, row Outbox) (DeliveryResult, error) {
		result, err := run(ctx, row)
		if err != nil {
			return result, err
		}
		return result, errors.New("synthetic crash after acceptance")
	})
}

func TestBM2DeliveryPostgresCrashReplayStableIDAndBody(t *testing.T) {
	store, _ := storeFixture(t)
	now := time.Now().UTC()
	body := insertDeliveryFixture(t, store, now)
	var ids, bodies, signatures []string
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		value, _ := io.ReadAll(r.Body)
		ids = append(ids, r.Header.Get("X-Okwhip-Event-Id"))
		bodies = append(bodies, string(value))
		signatures = append(signatures, r.Header.Get("X-Okwhip-Signature"))
		w.WriteHeader(202)
	}))
	defer receiver.Close()
	worker := pgDeliveryWorker(rollbackDeliveryStore{store}, &now, receiver)
	if _, err := worker.deliverNext(context.Background()); err == nil {
		t.Fatal("crash committed")
	}
	row, _ := store.DB.GetOne(context.Background(), `SELECT status,attempts FROM okwhip_webhook_outbox`)
	if row["status"].String() != "pending" || row["attempts"].Int() != 0 {
		t.Fatal("failed commit changed state")
	}
	now = now.Add(3 * time.Second)
	worker.store = store
	if _, err := worker.deliverNext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] != ids[1] || bodies[0] != string(body) || bodies[1] != string(body) || signatures[0] == signatures[1] {
		t.Fatal("crash replay contract")
	}
}

func TestBM2DeliveryPostgresTimeoutAndShutdown(t *testing.T) {
	store, _ := storeFixture(t)
	now := time.Now().UTC()
	insertDeliveryFixture(t, store, now)
	worker := &deliveryWorker{store: store, cfg: Config{enabled: true, endpoint: mustDeliveryURL(), secret: []byte(strings.Repeat("s", 32))}, now: func() time.Time { return now }, jitter: func(delay time.Duration) time.Duration { return delay }, sender: senderFunc(func(*http.Request) (*http.Response, error) { return nil, context.DeadlineExceeded })}
	if _, err := worker.deliverNext(context.Background()); err != nil {
		t.Fatal(err)
	}
	row, _ := store.DB.GetOne(context.Background(), `SELECT status,attempts,last_error,next_attempt_at FROM okwhip_webhook_outbox`)
	if row["status"].String() != "pending" || row["attempts"].Int() != 1 || row["last_error"].String() != "request timeout" || row["next_attempt_at"].Time().Sub(now).Round(time.Second) != time.Minute {
		t.Fatalf("timeout lost %v", row)
	}
	// Verify cancellation during a live row transaction rolls back, not a retry.
	now = now.Add(time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	worker.sender = senderFunc(func(*http.Request) (*http.Response, error) { cancel(); return nil, context.Canceled })
	_, err := worker.deliverNext(ctx)
	if err == nil {
		t.Fatal("shutdown error hidden")
	}
	value, err := store.DB.GetValue(context.Background(), `SELECT attempts FROM okwhip_webhook_outbox`)
	attempts := value.Int()
	if err != nil || attempts != 1 {
		t.Fatalf("shutdown commit %d %v", attempts, err)
	}
}

func mustDeliveryURL() *url.URL {
	endpoint, _ := url.Parse("https://callback.example.invalid")
	return endpoint
}
