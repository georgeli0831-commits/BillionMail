package webhook

import (
	"bytes"
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"
)

func TestBM2ResolverLateMappingRestartAndExpiry(t *testing.T) {
	s, other := storeFixture(t)
	ctx, now := context.Background(), time.Now().UTC()
	if err := s.CaptureLogBatch(ctx, []DeliveryObservation{sampleObservation("q-late", "sent", now), sampleObservation("q-expired", "sent", now)}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResolveBatch(ctx, now.Add(time.Second), 10); err != nil || tableCount(t, s.DB, "okwhip_webhook_outbox") != 0 {
		t.Fatalf("unmapped event emitted: %v", err)
	}
	addAPIRef(t, s, 1, "late-message")
	addAPIRef(t, s, 2, "expired-message")
	// The late mapping comes from the real upstream table; durable captures are
	// also consulted, but historical reconciliation must work after restart.
	mustExec(t, s.DB, `INSERT INTO mailstat_message_ids VALUES ('q-late','late-message')`)
	mustExec(t, s.DB, `UPDATE okwhip_webhook_source SET captured_at=? WHERE queue_id='q-expired'`, now.Add(-24*time.Hour))
	if _, err := other.ResolveBatch(ctx, now.Add(2*time.Minute), 10); err != nil {
		t.Fatal(err)
	}
	if tableCount(t, s.DB, "okwhip_webhook_outbox") != 1 {
		t.Fatal("late mapping did not resolve")
	}
	if err := s.CaptureLogBatch(ctx, []DeliveryObservation{sampleObservation("q-expired", "sent", now.Add(time.Hour))}, []MessageMapping{{QueueID: "q-expired", MessageID: "expired-message"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(s.DB).ResolveBatch(ctx, now.Add(time.Hour), 10); err != nil {
		t.Fatal(err)
	}
	metrics, err := s.Metrics(ctx)
	if err != nil || metrics.Expired != 1 || metrics.Unresolved != 0 || metrics.Pending != 1 {
		t.Fatalf("terminal expiry changed: %+v %v", metrics, err)
	}
	if tableCount(t, s.DB, "okwhip_webhook_events") != 1 {
		t.Fatal("expired source reopened after mapping")
	}
}

func TestBM2ResolverRollbackAndConcurrentClaims(t *testing.T) {
	s, other := storeFixture(t)
	ctx, now := context.Background(), time.Now().UTC()
	addAPIRef(t, s, 1, "rfc-message")
	if err := s.CaptureLogBatch(ctx, []DeliveryObservation{sampleObservation("q", "sent", now)}, []MessageMapping{{QueueID: "q", MessageID: "rfc-message"}}); err != nil {
		t.Fatal(err)
	}
	mustExec(t, s.DB, `CREATE FUNCTION bm2_reject_outbox() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic rollback'; END $$`)
	mustExec(t, s.DB, `CREATE TRIGGER bm2_reject BEFORE INSERT ON okwhip_webhook_outbox FOR EACH ROW EXECUTE FUNCTION bm2_reject_outbox()`)
	if _, err := s.ResolveBatch(ctx, now.Add(time.Second), 10); err == nil {
		t.Fatal("outbox failure must propagate")
	}
	row, err := s.DB.GetOne(ctx, `SELECT state FROM okwhip_webhook_source`)
	if err != nil || row["state"].String() != "pending" || tableCount(t, s.DB, "okwhip_webhook_events") != 0 {
		t.Fatal("source acknowledged or UUID committed without outbox")
	}
	mustExec(t, s.DB, `DROP TRIGGER bm2_reject ON okwhip_webhook_outbox`)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			store := s
			if i%2 != 0 {
				store = other
			}
			if _, err := store.ResolveBatch(ctx, now.Add(time.Second), 10); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	if tableCount(t, s.DB, "okwhip_webhook_events") != 1 || tableCount(t, s.DB, "okwhip_webhook_outbox") != 1 {
		t.Fatal("concurrent resolver duplicated or lost event")
	}
	first, err := s.DB.GetOne(ctx, `SELECT event_id,body_utf8 FROM okwhip_webhook_outbox`)
	if err != nil {
		t.Fatal(err)
	}
	var payload Payload
	if err = json.Unmarshal(first["body_utf8"].Bytes(), &payload); err != nil || payload.EventID != first["event_id"].String() || payload.LogID == nil || *payload.LogID != 1 {
		t.Fatalf("production resolver did not store raw UTF-8 JSON bytes: %+v %v", payload, err)
	}
	canonical, err := json.Marshal(payload)
	if err != nil || !bytes.Equal(canonical, first["body_utf8"].Bytes()) {
		t.Fatal("production payload serialization and persisted raw bytes differ")
	}
	if _, err := NewStore(s.DB).ResolveBatch(ctx, now.Add(time.Hour), 10); err != nil {
		t.Fatal(err)
	}
	second, err := s.DB.GetOne(ctx, `SELECT event_id,body_utf8 FROM okwhip_webhook_outbox`)
	if err != nil || first["event_id"].String() != second["event_id"].String() || first["body_utf8"].String() != second["body_utf8"].String() {
		t.Fatal("event identity changed on restart")
	}
}

func TestBM2ResolverRecipientCaseIsExact(t *testing.T) {
	s, _ := storeFixture(t)
	ctx, now := context.Background(), time.Now().UTC()
	addAPIRef(t, s, 1, "case-message")
	observation := sampleObservation("case-queue", "sent", now)
	observation.Recipient = "Synthetic@example.invalid"
	if err := s.CaptureLogBatch(ctx, []DeliveryObservation{observation}, []MessageMapping{{QueueID: "case-queue", MessageID: "case-message"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResolveBatch(ctx, now.Add(time.Second), 10); err != nil || tableCount(t, s.DB, "okwhip_webhook_events") != 0 {
		t.Fatalf("recipient case mismatch guessed: %v", err)
	}
	metrics, err := s.Metrics(ctx)
	if err != nil || metrics.Unresolved != 1 {
		t.Fatalf("case mismatch must remain unresolved: %+v %v", metrics, err)
	}
}

func TestBM2ResolverLowerIDLateCommit(t *testing.T) {
	s, other := storeFixture(t)
	ctx, now := context.Background(), time.Now().UTC()
	addAPIRef(t, s, 1, "rfc-message")
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`INSERT INTO okwhip_webhook_source(dedupe_key,kind,queue_id,recipient,event_type,occurred_at)
 VALUES ('lower-id','delivery','q-low','synthetic@example.invalid','sent',?)`, now); err != nil {
		t.Fatal(err)
	}
	if err = other.CaptureLogBatch(ctx, []DeliveryObservation{sampleObservation("q-high", "sent", now)}, []MessageMapping{{QueueID: "q-high", MessageID: "rfc-message"}, {QueueID: "q-low", MessageID: "rfc-message"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = other.ResolveBatch(ctx, now.Add(time.Second), 10); err != nil || tableCount(t, other.DB, "okwhip_webhook_outbox") != 1 {
		t.Fatalf("higher committed row missing: %v", err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err = other.ResolveBatch(ctx, now.Add(2*time.Second), 10); err != nil || tableCount(t, s.DB, "okwhip_webhook_outbox") != 2 {
		t.Fatalf("lower ID late commit skipped: %v", err)
	}
}

func TestBM2ResolverAmbiguousRecipientAndEventFilter(t *testing.T) {
	s, _ := storeFixture(t)
	ctx, now := context.Background(), time.Now().UTC()
	addAPIRef(t, s, 1, "ambiguous")
	addAPIRef(t, s, 2, "ambiguous")
	if err := s.CaptureLogBatch(ctx, []DeliveryObservation{sampleObservation("q", "sent", now)}, []MessageMapping{{QueueID: "q", MessageID: "ambiguous"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResolveBatch(ctx, now.Add(time.Second), 10); err != nil || tableCount(t, s.DB, "okwhip_webhook_events") != 0 {
		t.Fatalf("ambiguous log guessed: %v", err)
	}
	mustExec(t, s.DB, `UPDATE okwhip_webhook_api_refs SET recipient='other@example.invalid' WHERE log_id=2`)
	if _, err := s.ResolveBatch(ctx, now.Add(2*time.Minute), 10); err != nil || tableCount(t, s.DB, "okwhip_webhook_events") != 1 {
		t.Fatalf("unique matching recipient did not resolve: %v", err)
	}
	t.Setenv(eventsEnv, "bounced")
	if err := s.CaptureLogBatch(ctx, []DeliveryObservation{sampleObservation("filtered", "sent", now)}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResolveBatch(ctx, now.Add(time.Second), 10); err != nil || tableCount(t, s.DB, "okwhip_webhook_events") != 1 {
		t.Fatalf("unconfigured event emitted: %v", err)
	}
}
