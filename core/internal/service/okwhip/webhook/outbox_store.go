package webhook

import (
	"context"
	"fmt"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

// The row lock remains held across the bounded HTTP callback and result commit.
// A crash after receiver acceptance may retry the identical event ID/body.
func (s *Store) WithDueOutbox(ctx context.Context, now time.Time, run func(context.Context, Outbox) (DeliveryResult, error)) (bool, error) {
	if !Enabled() {
		return false, nil
	}
	// The sender owns the 10s POST timeout. Allow five further seconds for the
	// database result update/commit, so a normal HTTP timeout records its retry.
	txCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	found := false
	err := s.DB.Transaction(txCtx, func(ctx context.Context, tx gdb.TX) error {
		row, err := tx.GetOne(`SELECT id,event_id,dedupe_key,type,body_utf8,attempts,created_at,next_attempt_at
 FROM okwhip_webhook_outbox WHERE status='pending' AND next_attempt_at<=?
 ORDER BY next_attempt_at,id LIMIT 1 FOR UPDATE SKIP LOCKED`, now.UTC())
		if err != nil || len(row) == 0 {
			return err
		}
		found = true
		outbox := Outbox{ID: row["id"].Int64(), EventID: row["event_id"].String(), DedupeKey: row["dedupe_key"].String(),
			Type: row["type"].String(), BodyUTF8: row["body_utf8"].Bytes(), Attempts: row["attempts"].Int(),
			CreatedAt: row["created_at"].Time(), NextAttemptAt: row["next_attempt_at"].Time()}
		result := DeliveryResult{Status: "dead", Attempts: outbox.Attempts, LastError: "delivery_window_expired"}
		if now.Before(outbox.CreatedAt.Add(24 * time.Hour)) {
			result, err = run(ctx, outbox)
			if err != nil {
				return err
			}
		}
		if result.Status != "pending" && result.Status != "delivered" && result.Status != "dead" {
			return fmt.Errorf("invalid webhook delivery state")
		}
		if result.Attempts < outbox.Attempts || result.Attempts > outbox.Attempts+1 {
			return fmt.Errorf("invalid webhook attempt count")
		}
		if result.Status == "pending" && result.NextAttemptAt.After(outbox.CreatedAt.Add(24*time.Hour)) {
			result.NextAttemptAt = outbox.CreatedAt.Add(24 * time.Hour)
		}
		_, err = tx.Exec(`UPDATE okwhip_webhook_outbox SET status=?,attempts=?,next_attempt_at=?,
 last_error=?,delivered_at=?,updated_at=? WHERE id=?`, result.Status, result.Attempts,
			result.NextAttemptAt.UTC(), bounded(result.LastError, 500), result.DeliveredAt, now.UTC(), outbox.ID)
		return err
	})
	return found, err
}

func (s *Store) Metrics(ctx context.Context) (Metrics, error) {
	if !Enabled() {
		return Metrics{}, nil
	}
	row, err := s.DB.GetOne(ctx, `SELECT
 (SELECT COUNT(*) FROM okwhip_webhook_outbox WHERE status='pending') AS pending,
 (SELECT COUNT(*) FROM okwhip_webhook_source WHERE state='pending' AND kind='delivery') AS unresolved,
 (SELECT COUNT(*) FROM okwhip_webhook_source WHERE state='expired') AS expired,
 (SELECT COUNT(*) FROM okwhip_webhook_outbox WHERE status='dead') AS dead`)
	if err != nil {
		return Metrics{}, err
	}
	return Metrics{Pending: row["pending"].Int64(), Unresolved: row["unresolved"].Int64(), Expired: row["expired"].Int64(), Dead: row["dead"].Int64()}, nil
}
