package webhook

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func sourceKey(parts ...interface{}) string {
	encoded, _ := json.Marshal(parts)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// CaptureLogBatch commits every immutable observation before the parser advances
// its legacy watermark. Conflicts preserve the first occurrence and deadline.
func (s *Store) CaptureLogBatch(ctx context.Context, observations []DeliveryObservation, mappings []MessageMapping) error {
	if !Enabled() {
		return nil
	}
	return s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		for _, mapping := range mappings {
			if mapping.QueueID == "" || mapping.MessageID == "" {
				continue
			}
			if _, err := tx.Exec(`INSERT INTO okwhip_webhook_mappings(queue_id,message_id) VALUES (?,?) ON CONFLICT DO NOTHING`, mapping.QueueID, mapping.MessageID); err != nil {
				return err
			}
		}
		for _, observation := range observations {
			if observation.Status != "sent" && observation.Status != "deferred" && observation.Status != "bounced" {
				continue
			}
			if observation.QueueID == "" || observation.Recipient == "" || observation.OccurredAt.IsZero() {
				return fmt.Errorf("incomplete webhook delivery observation")
			}
			key := sourceKey("delivery", observation.QueueID, observation.Status, observation.DSNStatus)
			_, err := tx.Exec(`INSERT INTO okwhip_webhook_source
 (dedupe_key,kind,queue_id,recipient,event_type,dsn_status,diagnostic,occurred_at)
 VALUES (?,'delivery',?,?,?,?,?,?) ON CONFLICT(dedupe_key) DO NOTHING`, key, observation.QueueID,
				observation.Recipient, observation.Status, observation.DSNStatus, bounded(observation.Diagnostic, 500), observation.OccurredAt.UTC())
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// CaptureUnsubscribeTx runs before the caller changes the locked contact. Its
// association is the group actually leaving active status, including all linked
// API templates. No mail is selected as an artificial owner of this transition.
func CaptureUnsubscribeTx(ctx context.Context, tx gdb.TX, contactID int64, previousActive, newActive int, occurredAt time.Time) error {
	if !Enabled() || previousActive == 0 || newActive != 0 {
		return nil
	}
	row, err := tx.Ctx(ctx).GetOne(`SELECT email,group_id,active FROM bm_contacts WHERE id=? FOR UPDATE`, contactID)
	if err != nil || len(row) == 0 || row["active"].Int() == 0 {
		return err
	}
	generation, err := tx.GetOne(`INSERT INTO okwhip_webhook_contact_generations(contact_id,generation) VALUES (?,1)
 ON CONFLICT(contact_id) DO UPDATE SET generation=okwhip_webhook_contact_generations.generation+1,updated_at=CURRENT_TIMESTAMP RETURNING generation`, contactID)
	if err != nil {
		return err
	}
	groupID, transition := row["group_id"].Int64(), generation["generation"].Int64()
	if groupID <= 0 {
		return nil
	}
	templates, err := tx.GetAll(`SELECT t.id FROM api_templates t
 WHERE t.group_id=? OR (COALESCE(t.group_id,0)<=0 AND EXISTS
 (SELECT 1 FROM bm_contact_groups g WHERE g.id=? AND g.name='api_group_'||t.id::text)) ORDER BY t.id FOR SHARE`, groupID, groupID)
	if err != nil {
		return err
	}
	for _, template := range templates {
		templateID := template["id"].Int64()
		key := sourceKey("unsubscribed", templateID, groupID, contactID, transition)
		_, err = tx.Exec(`INSERT INTO okwhip_webhook_source
 (dedupe_key,kind,recipient,event_type,occurred_at,api_template_id,group_id,contact_id,transition)
 VALUES (?,'unsubscribed',?,'unsubscribed',?,?,?,?,?) ON CONFLICT(dedupe_key) DO NOTHING`,
			key, strings.ToLower(strings.TrimSpace(row["email"].String())), occurredAt.UTC(), templateID, groupID, contactID, transition)
		if err != nil {
			return err
		}
	}
	return nil
}
