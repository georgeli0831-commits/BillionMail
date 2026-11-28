package webhook

import (
	"context"
	"testing"
	"time"
)

func TestBM2CleanupBoundedPayloadRegistryAndPendingRefs(t *testing.T) {
	s, _ := storeFixture(t)
	ctx, now := context.Background(), time.Now().UTC()
	addAPIRef(t, s, 1, "m")
	observations := []DeliveryObservation{sampleObservation("delivered", "sent", now), sampleObservation("dead", "bounced", now), sampleObservation("recent", "sent", now), sampleObservation("pending", "sent", now)}
	var mappings []MessageMapping
	for _, item := range observations[:3] {
		mappings = append(mappings, MessageMapping{QueueID: item.QueueID, MessageID: "m"})
	}
	if err := s.CaptureLogBatch(ctx, observations, mappings); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResolveBatch(ctx, now.Add(time.Second), 10); err != nil {
		t.Fatal(err)
	}
	mustExec(t, s.DB, `UPDATE okwhip_webhook_outbox SET status='delivered',delivered_at=?,created_at=? WHERE type='sent'`, now.Add(-31*24*time.Hour), now.Add(-32*24*time.Hour))
	mustExec(t, s.DB, `UPDATE okwhip_webhook_outbox SET status='dead',created_at=? WHERE type='bounced'`, now.Add(-91*24*time.Hour))
	mustExec(t, s.DB, `UPDATE okwhip_webhook_api_refs SET created_at=?`, now.Add(-100*24*time.Hour))
	deleted, err := s.Cleanup(ctx, now, 1)
	if err != nil || deleted != 1 || tableCount(t, s.DB, "okwhip_webhook_outbox") != 2 {
		t.Fatalf("cleanup not bounded: deleted=%d err=%v", deleted, err)
	}
	if tableCount(t, s.DB, "okwhip_webhook_events") != 3 || tableCount(t, s.DB, "okwhip_webhook_api_refs") != 1 {
		t.Fatal("cleanup removed registry or a pending association reference")
	}
	if _, err = s.Cleanup(ctx, now, 10); err != nil || tableCount(t, s.DB, "okwhip_webhook_outbox") != 0 {
		t.Fatalf("eligible cleanup failed: %v", err)
	}
	count, err := s.DB.GetCount(ctx, `SELECT COUNT(*) FROM okwhip_webhook_source WHERE state='resolved' AND recipient IS NOT NULL`)
	if err != nil || count != 0 {
		t.Fatal("resolved source payload survived its outbox retention")
	}
	// Even if a historic resolved source is replayed after payload cleanup, its
	// independent UUID registry prevents allocating a new event or payload.
	mustExec(t, s.DB, `DELETE FROM okwhip_webhook_source WHERE queue_id IS NULL`)
	if err = s.CaptureLogBatch(ctx, observations[:1], mappings[:1]); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ResolveBatch(ctx, now.Add(time.Minute), 10); err != nil || tableCount(t, s.DB, "okwhip_webhook_outbox") != 0 || tableCount(t, s.DB, "okwhip_webhook_events") != 3 {
		t.Fatalf("registry did not survive payload cleanup: %v", err)
	}
	// Reference cleanup waits for even a presently unmapped source, since its
	// mapping could still arrive within its 24-hour resolution window.
	mustExec(t, s.DB, `UPDATE okwhip_webhook_source SET captured_at=? WHERE state='pending'`, now.Add(-25*time.Hour))
	if _, err = s.ResolveBatch(ctx, now.Add(2*time.Minute), 10); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Cleanup(ctx, now.Add(2*time.Minute), 10); err != nil || tableCount(t, s.DB, "okwhip_webhook_api_refs") != 0 {
		t.Fatalf("old completed reference not cleaned: %v", err)
	}
}
