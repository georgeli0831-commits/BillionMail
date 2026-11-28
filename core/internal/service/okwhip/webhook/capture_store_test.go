package webhook

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func TestBM2CaptureAtomicFirstOccurrence(t *testing.T) {
	s, _ := storeFixture(t)
	ctx, now := context.Background(), time.Now().UTC()
	first := sampleObservation("queue-a", "deferred", now)
	if err := s.CaptureLogBatch(ctx, []DeliveryObservation{first, sampleObservation("queue-a", "sent", now.Add(time.Second))}, nil); err != nil {
		t.Fatal(err)
	}
	first.Diagnostic, first.OccurredAt = "replacement must not win", now.Add(time.Hour)
	if err := s.CaptureLogBatch(ctx, []DeliveryObservation{first}, nil); err != nil {
		t.Fatal(err)
	}
	row, err := s.DB.GetOne(ctx, `SELECT diagnostic,occurred_at FROM okwhip_webhook_source WHERE event_type='deferred'`)
	if err != nil || row["diagnostic"].String() != "synthetic fixture" || row["occurred_at"].Time().Sub(now).Abs() > time.Microsecond {
		t.Fatalf("first source changed: %v %v", row, err)
	}
	if count := tableCount(t, s.DB, "okwhip_webhook_source"); count != 2 {
		t.Fatalf("captured=%d", count)
	}
	bad := sampleObservation("", "sent", now)
	if err := s.CaptureLogBatch(ctx, []DeliveryObservation{sampleObservation("rolled-back", "sent", now), bad}, []MessageMapping{{QueueID: "rolled-back", MessageID: "m"}}); err == nil {
		t.Fatal("invalid source must roll back entire capture batch")
	}
	if tableCount(t, s.DB, "okwhip_webhook_source") != 2 || tableCount(t, s.DB, "okwhip_webhook_mappings") != 0 {
		t.Fatal("capture transaction partially committed")
	}
}

func TestBM2RefsMissingExternalAndDeletion(t *testing.T) {
	s, _ := storeFixture(t)
	ctx, now := context.Background(), time.Now().UTC()
	mustExec(t, s.DB, `INSERT INTO api_templates(id,group_id) VALUES (1,1)`)
	mustExec(t, s.DB, `INSERT INTO api_mail_logs(id,api_id,recipient,message_id) VALUES (7,1,'synthetic@example.invalid','rfc-message')`)
	if err := s.ReconcileAPIRefs(ctx); err != nil {
		t.Fatalf("BM1-off missing external_id: %v", err)
	}
	row, err := s.DB.GetOne(ctx, `SELECT external_id FROM okwhip_webhook_api_refs WHERE log_id=7`)
	if err != nil || !row["external_id"].IsNil() {
		t.Fatalf("missing external_id must snapshot NULL: %v %v", row, err)
	}
	// Exercise the pre-delete snapshot rather than relying on startup's copy.
	mustExec(t, s.DB, `DELETE FROM okwhip_webhook_api_refs`)
	if err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := SnapshotAPIDeletionTx(ctx, tx, 1); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM api_mail_logs WHERE api_id=1`); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM api_templates WHERE id=1`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.CaptureLogBatch(ctx, []DeliveryObservation{sampleObservation("q-deleted", "bounced", now)}, []MessageMapping{{QueueID: "q-deleted", MessageID: "rfc-message"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResolveBatch(ctx, now.Add(time.Second), 10); err != nil {
		t.Fatal(err)
	}
	row, err = s.DB.GetOne(ctx, `SELECT payload->>'log_id' AS log_id FROM okwhip_webhook_outbox`)
	if err != nil || len(row) == 0 || row["log_id"].Int64() != 7 {
		t.Fatalf("deleted API ownership lost: %v %v", row, err)
	}
	if err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := SnapshotAPIRefTx(ctx, tx, APIRef{LogID: 99, APITemplateID: 1, MessageID: "rollback", Recipient: "a@example.invalid"}); err != nil {
			return err
		}
		return errors.New("synthetic queue failure")
	}); err == nil || tableCount(t, s.DB, "okwhip_webhook_api_refs") != 1 {
		t.Fatal("queue reference did not roll back")
	}
}

func TestBM2RefsExternalColumnPreserved(t *testing.T) {
	s, _ := storeFixture(t)
	mustExec(t, s.DB, `ALTER TABLE api_mail_logs ADD COLUMN external_id TEXT`)
	mustExec(t, s.DB, `INSERT INTO api_templates(id,group_id) VALUES (1,1)`)
	mustExec(t, s.DB, `INSERT INTO api_mail_logs(api_id,recipient,message_id,external_id) VALUES (1,'synthetic@example.invalid','m','synthetic-external')`)
	if err := s.ReconcileAPIRefs(context.Background()); err != nil {
		t.Fatal(err)
	}
	row, err := s.DB.GetOne(context.Background(), `SELECT external_id FROM okwhip_webhook_api_refs`)
	if err != nil || row["external_id"].String() != "synthetic-external" {
		t.Fatalf("external ID lost: %v %v", row, err)
	}
}
