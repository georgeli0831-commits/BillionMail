package webhook

import (
	"context"
	"encoding/json"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/google/uuid"
)

// ResolveBatch claims pending rows, never a maximum ID cursor. A lower sequence
// allocated before another transaction commits remains eligible on the next run.
func (s *Store) ResolveBatch(ctx context.Context, now time.Time, limit int) (int, error) {
	if !Enabled() {
		return 0, nil
	}
	processed := 0
	err := s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		rows, err := tx.GetAll(`SELECT * FROM okwhip_webhook_source
 WHERE state='pending' AND next_resolve_at<=? ORDER BY id LIMIT ? FOR UPDATE SKIP LOCKED`, now.UTC(), batchLimit(limit))
		if err != nil {
			return err
		}
		for _, row := range rows {
			if err = resolveOne(ctx, tx, row, now.UTC()); err != nil {
				return err
			}
			processed++
		}
		return nil
	})
	return processed, err
}

func resolveOne(ctx context.Context, tx gdb.TX, row gdb.Record, now time.Time) error {
	id, kind := row["id"].Int64(), row["kind"].String()
	if !EventEnabled(row["event_type"].String()) {
		return acknowledge(tx, id, "ignored", nil, now)
	}
	payload := Payload{Schema: 1, Type: row["event_type"].String(), Recipient: row["recipient"].String(),
		OccurredAt: row["occurred_at"].Time().UTC().Format(time.RFC3339Nano)}
	if kind == "unsubscribed" {
		templateID, groupID := row["api_template_id"].Int64(), row["group_id"].Int64()
		payload.APITemplateID, payload.GroupID = &templateID, &groupID
	} else {
		if !now.Before(row["captured_at"].Time().Add(24 * time.Hour)) {
			return acknowledge(tx, id, "expired", nil, now)
		}
		refs, err := tx.GetAll(`SELECT DISTINCT r.log_id,r.message_id,r.external_id
 FROM okwhip_webhook_api_refs r JOIN (
 SELECT message_id FROM okwhip_webhook_mappings WHERE queue_id=?
 UNION SELECT message_id FROM mailstat_message_ids WHERE postfix_message_id=?
 ) m ON m.message_id=r.message_id WHERE r.recipient=?`, row["queue_id"].String(), row["queue_id"].String(), payload.Recipient)
		if err != nil {
			return err
		}
		if len(refs) != 1 {
			_, err = tx.Exec(`UPDATE okwhip_webhook_source SET next_resolve_at=?,updated_at=? WHERE id=?`, now.Add(time.Minute), now, id)
			return err
		}
		logID, messageID := refs[0]["log_id"].Int64(), refs[0]["message_id"].String()
		payload.LogID, payload.MessageID = &logID, &messageID
		if !refs[0]["external_id"].IsNil() {
			external := refs[0]["external_id"].String()
			payload.ExternalID = &external
		}
		if row["dsn_status"].String() != "" || row["diagnostic"].String() != "" {
			payload.DSN = &DSN{Status: row["dsn_status"].String(), Diagnostic: bounded(row["diagnostic"].String(), 500)}
		}
	}
	key := row["dedupe_key"].String()
	eventID := uuid.NewString()
	registry, err := tx.GetOne(`INSERT INTO okwhip_webhook_events(event_id,dedupe_key) VALUES (?,?)
 ON CONFLICT(dedupe_key) DO NOTHING RETURNING event_id`, eventID, key)
	if err != nil {
		return err
	}
	if len(registry) == 0 {
		previous, err := tx.GetOne(`SELECT event_id FROM okwhip_webhook_events WHERE dedupe_key=?`, key)
		if err != nil {
			return err
		}
		eventID = previous["event_id"].String()
		return acknowledge(tx, id, "resolved", eventID, now)
	}
	payload.EventID = eventID
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.Ctx(ctx).Exec(`INSERT INTO okwhip_webhook_outbox
 (event_id,dedupe_key,type,payload,body_utf8,next_attempt_at,created_at,updated_at)
 VALUES (?,?,?,CAST(? AS JSONB),convert_to(?,'UTF8'),?,?,?)`, eventID, key, payload.Type, string(body), string(body), now, now, now)
	if err != nil {
		return err
	}
	return acknowledge(tx, id, "resolved", eventID, now)
}

func acknowledge(tx gdb.TX, id int64, state string, eventID interface{}, now time.Time) error {
	_, err := tx.Exec(`UPDATE okwhip_webhook_source SET state=?,event_id=?,acknowledged_at=?,updated_at=? WHERE id=?`, state, eventID, now, now, id)
	return err
}
