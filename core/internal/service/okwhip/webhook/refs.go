package webhook

import (
	"context"
	"fmt"

	"github.com/gogf/gf/v2/database/gdb"
)

// SnapshotAPIRefTx belongs to the queue transaction, so successful queueing
// cannot leave a reference that disappears with a later template deletion.
func SnapshotAPIRefTx(ctx context.Context, tx gdb.TX, ref APIRef) error {
	if !Enabled() {
		return nil
	}
	if ref.LogID <= 0 || ref.APITemplateID <= 0 || ref.MessageID == "" || ref.Recipient == "" {
		return fmt.Errorf("incomplete webhook API reference")
	}
	_, err := tx.Ctx(ctx).Exec(`INSERT INTO okwhip_webhook_api_refs
 (log_id,message_id,recipient,external_id,api_template_id,group_id) VALUES (?,?,?,?,?,?)
 ON CONFLICT(log_id) DO NOTHING`, ref.LogID, ref.MessageID, ref.Recipient, ref.ExternalID, ref.APITemplateID, ref.GroupID)
	return err
}

func SnapshotAPIRefsTx(ctx context.Context, tx gdb.TX, refs []APIRef) error {
	for _, ref := range refs {
		if err := SnapshotAPIRefTx(ctx, tx, ref); err != nil {
			return err
		}
	}
	return nil
}

// Query the capability rather than selecting a column which BM1 may never have
// created. The decision is made once for this reconciliation transaction.
func snapshotExistingTx(ctx context.Context, tx gdb.TX, templateID *int64) error {
	capability, err := tx.Ctx(ctx).GetOne(`SELECT EXISTS(SELECT 1 FROM information_schema.columns
 WHERE table_schema=current_schema() AND table_name='api_mail_logs' AND column_name='external_id') AS present`)
	if err != nil {
		return err
	}
	external := "NULL"
	if capability["present"].Bool() {
		external = "l.external_id"
	}
	query := `INSERT INTO okwhip_webhook_api_refs(log_id,message_id,recipient,external_id,api_template_id,group_id)
 SELECT l.id,l.message_id,l.recipient,` + external + `,l.api_id,t.group_id
 FROM api_mail_logs l LEFT JOIN api_templates t ON t.id=l.api_id`
	var args []interface{}
	if templateID != nil {
		query += " WHERE l.api_id=?"
		args = append(args, *templateID)
	}
	query += " ON CONFLICT(log_id) DO NOTHING"
	_, err = tx.Exec(query, args...)
	return err
}

func (s *Store) ReconcileAPIRefs(ctx context.Context) error {
	if !Enabled() {
		return nil
	}
	return s.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		return snapshotExistingTx(ctx, tx, nil)
	})
}

func SnapshotAPIDeletionTx(ctx context.Context, tx gdb.TX, templateID int64) error {
	if !Enabled() {
		return nil
	}
	if _, err := tx.Ctx(ctx).GetOne(`SELECT id FROM api_templates WHERE id=? FOR UPDATE`, templateID); err != nil {
		return err
	}
	return snapshotExistingTx(ctx, tx, &templateID)
}
