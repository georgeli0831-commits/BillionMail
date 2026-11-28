// Okwhip modification, 2026-11-28: PostgreSQL transaction adapter for BM1.
package okwhip

import (
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/webhook"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

type PostgresStore struct {
	DB gdb.DB
	// Prepare runs only for a new message, after the suppression check, in the
	// same transaction as its queued log and idempotency mapping.
	Prepare func(context.Context, gdb.TX) error
}
type postgresTransaction struct {
	tx      gdb.TX
	prepare func(context.Context, gdb.TX) error
}

const lookupSQL = `SELECT log_id, message_id, external_id FROM okwhip_send_ids
 WHERE key_fingerprint=? AND external_id=? AND created_at>=?`

func identifiers(row gdb.Record) (Identifiers, bool) {
	if len(row) == 0 {
		return Identifiers{}, false
	}
	externalID := row["external_id"].String()
	return Identifiers{LogID: row["log_id"].Int64(), MessageID: row["message_id"].String(), ExternalID: &externalID}, true
}

func (s PostgresStore) Find(ctx context.Context, fingerprint, externalID string, since time.Time) (Identifiers, bool, error) {
	row, err := s.DB.GetOne(ctx, lookupSQL, fingerprint, externalID, since.Unix())
	ids, found := identifiers(row)
	return ids, found, err
}

func (s PostgresStore) WithKey(ctx context.Context, fingerprint, externalID string, run func(QueueTransaction) error) error {
	return s.DB.TransactionWithOptions(ctx, gdb.TxOptions{Propagation: gdb.PropagationRequired, Isolation: sql.LevelReadCommitted}, func(ctx context.Context, tx gdb.TX) error {
		// Lock order is U1 global shared, then BM1 key, then contact/template.
		if err := suppression.AcquireTx(ctx, tx); err != nil {
			return err
		}
		if externalID != "" {
			// The transaction-scoped lock serializes callers across all core processes.
			// Hash collisions only serialize unrelated requests; the full key is checked below.
			digest := sha256.Sum256([]byte("okwhip-bm1:" + fingerprint + ":" + externalID))
			lockID := int64(binary.BigEndian.Uint64(digest[:8]))
			if _, err := tx.Exec("SELECT pg_advisory_xact_lock(?)", lockID); err != nil {
				return err
			}
		}
		return run(postgresTransaction{tx: tx, prepare: s.Prepare})
	})
}

func (s postgresTransaction) Find(fingerprint, externalID string, since time.Time) (Identifiers, bool, error) {
	row, err := s.tx.GetOne(lookupSQL, fingerprint, externalID, since.Unix())
	ids, found := identifiers(row)
	return ids, found, err
}

func (s postgresTransaction) Insert(message QueueMessage) (Identifiers, error) {
	if err := suppression.CheckTx(s.tx.GetCtx(), s.tx, message.Recipient); err != nil {
		return Identifiers{}, err
	}
	if s.prepare != nil {
		if err := s.prepare(s.tx.GetCtx(), s.tx); err != nil {
			return Identifiers{}, err
		}
	}
	// Recheck at the insertion boundary; the transaction lock excludes concurrent
	// additions until all contact, queue and mapping writes have committed.
	if err := suppression.CheckTx(s.tx.GetCtx(), s.tx, message.Recipient); err != nil {
		return Identifiers{}, err
	}
	groupID := int64(message.GroupID)
	if webhook.Enabled() {
		var err error
		groupID, err = webhook.QueueTemplateGroupTx(s.tx.GetCtx(), s.tx, int64(message.APIID))
		if err != nil {
			return Identifiers{}, err
		}
	}
	attribs, err := json.Marshal(message.Attribs)
	if err != nil {
		return Identifiers{}, err
	}
	if message.Attribs == nil {
		attribs = []byte("{}")
	}
	var externalID interface{}
	if message.ExternalID != "" {
		externalID = message.ExternalID
	}
	row, err := s.tx.GetOne(`INSERT INTO api_mail_logs
 (api_id,recipient,message_id,addresser,status,error_message,send_time,create_time,attribs,external_id)
 VALUES (?,?,?,?,0,'',0,?,CAST(? AS JSONB),?) RETURNING id`, message.APIID, message.Recipient,
		message.MessageID, message.Addresser, message.Now.Unix(), string(attribs), externalID)
	if err != nil {
		return Identifiers{}, err
	}
	ids := Identifiers{LogID: row["id"].Int64(), MessageID: message.MessageID}
	if message.ExternalID != "" {
		value := message.ExternalID
		ids.ExternalID = &value
	}
	if err := webhook.SnapshotAPIRefTx(s.tx.GetCtx(), s.tx, webhook.APIRef{LogID: ids.LogID, MessageID: ids.MessageID, Recipient: message.Recipient, ExternalID: ids.ExternalID, APITemplateID: int64(message.APIID), GroupID: groupID}); err != nil {
		return Identifiers{}, err
	}
	return ids, nil
}

func (s postgresTransaction) Remember(fingerprint, externalID string, ids Identifiers, now time.Time) error {
	_, err := s.tx.Exec(`INSERT INTO okwhip_send_ids(key_fingerprint,external_id,log_id,message_id,created_at)
 VALUES (?,?,?,?,?) ON CONFLICT(key_fingerprint,external_id) DO UPDATE SET
 log_id=EXCLUDED.log_id,message_id=EXCLUDED.message_id,created_at=EXCLUDED.created_at`,
		fingerprint, externalID, ids.LogID, ids.MessageID, now.Unix())
	return err
}
