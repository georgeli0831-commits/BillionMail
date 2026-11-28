package webhook

import (
	"context"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func (s *Store) Cleanup(ctx context.Context, now time.Time, limit int) (int64, error) {
	if !Enabled() {
		return 0, nil
	}
	var deleted int64
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		rows, err := tx.GetAll(`SELECT id,event_id FROM okwhip_webhook_outbox
 WHERE (status='delivered' AND delivered_at<?) OR (status='dead' AND created_at<?)
 ORDER BY id LIMIT ? FOR UPDATE SKIP LOCKED`, now.Add(-30*24*time.Hour), now.Add(-90*24*time.Hour), batchLimit(limit))
		if err != nil {
			return err
		}
		for _, row := range rows {
			if _, err = tx.Exec(`UPDATE okwhip_webhook_source SET queue_id=NULL,recipient=NULL,dsn_status=NULL,
 diagnostic=NULL,api_template_id=NULL,group_id=NULL,contact_id=NULL,transition=NULL,updated_at=? WHERE event_id=?`, now, row["event_id"].String()); err != nil {
				return err
			}
			if _, err = tx.Exec(`DELETE FROM okwhip_webhook_outbox WHERE id=?`, row["id"].Int64()); err != nil {
				return err
			}
			deleted++
		}
		// Expiry markers retain only their source hash/state/times. Pending facts
		// and the independent event registry are never removed here.
		_, err = tx.Exec(`UPDATE okwhip_webhook_source SET queue_id=NULL,recipient=NULL,dsn_status=NULL,diagnostic=NULL,updated_at=?
 WHERE id IN (SELECT id FROM okwhip_webhook_source WHERE state IN ('expired','ignored') AND recipient IS NOT NULL ORDER BY id LIMIT ?)`, now, batchLimit(limit))
		if err != nil {
			return err
		}
		// Even a presently unmapped pending source might acquire a late mapping,
		// so references are retained while any delivery association is pending.
		_, err = tx.Exec(`DELETE FROM okwhip_webhook_api_refs WHERE log_id IN (
 SELECT r.log_id FROM okwhip_webhook_api_refs r WHERE r.created_at<?
 AND NOT EXISTS(SELECT 1 FROM api_mail_logs l WHERE l.id=r.log_id)
 AND NOT EXISTS(SELECT 1 FROM okwhip_webhook_source s WHERE s.state='pending' AND s.kind='delivery')
 ORDER BY r.log_id LIMIT ?)`, now.Add(-90*24*time.Hour), batchLimit(limit))
		if err != nil {
			return err
		}
		_, err = tx.Exec(`DELETE FROM okwhip_webhook_mappings WHERE (queue_id,message_id) IN (
 SELECT m.queue_id,m.message_id FROM okwhip_webhook_mappings m WHERE m.created_at<?
 AND NOT EXISTS(SELECT 1 FROM okwhip_webhook_source s WHERE s.state='pending' AND s.queue_id=m.queue_id)
 ORDER BY m.queue_id,m.message_id LIMIT ?)`, now.Add(-90*24*time.Hour), batchLimit(limit))
		return err
	})
	return deleted, err
}
