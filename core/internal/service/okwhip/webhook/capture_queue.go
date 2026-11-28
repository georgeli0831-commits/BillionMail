package webhook

import (
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"fmt"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

// QueueTemplateGroupTx protects queue/reference creation against API deletion.
// Auto-created API groups are the deterministic group used by upstream's send
// path when api_templates.group_id is zero; no email-history guess is used.
func QueueTemplateGroupTx(ctx context.Context, tx gdb.TX, templateID int64) (int64, error) {
	if !Enabled() {
		return 0, nil
	}
	row, err := tx.Ctx(ctx).GetOne(`SELECT group_id FROM api_templates WHERE id=? FOR SHARE`, templateID)
	if err != nil {
		return 0, err
	}
	if len(row) == 0 {
		return 0, fmt.Errorf("API template is unavailable")
	}
	if group := row["group_id"].Int64(); group > 0 {
		return group, nil
	}
	group, err := tx.GetOne(`SELECT id FROM bm_contact_groups WHERE name=?`, fmt.Sprintf("api_group_%d", templateID))
	if err != nil {
		return 0, err
	}
	if len(group) == 0 {
		return 0, fmt.Errorf("API contact group is unavailable")
	}
	return group["id"].Int64(), nil
}

// QueueAPILogs is used exclusively by enabled legacy single/batch insert paths.
// Capturing IDs and inserting the original queued log commit or roll back as one.
func QueueAPILogs(ctx context.Context, db gdb.DB, rows []g.Map) error {
	if !Enabled() {
		return fmt.Errorf("webhook queue hook requires enabled configuration")
	}
	return db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		return QueueAPILogsTx(ctx, tx, rows)
	})
}

// QueueAPILogsTx joins the caller's contact transaction. Suppression is checked
// again here at the queue boundary and its lock is held until the outer commit.
func QueueAPILogsTx(ctx context.Context, tx gdb.TX, rows []g.Map) error {
	if err := suppression.AcquireTx(ctx, tx); err != nil {
		return err
	}
	for _, data := range rows {
		if err := suppression.CheckTx(ctx, tx, g.NewVar(data["recipient"]).String()); err != nil {
			return err
		}
		templateID := g.NewVar(data["api_id"]).Int64()
		groupID, err := QueueTemplateGroupTx(ctx, tx, templateID)
		if err != nil {
			return err
		}
		id, err := tx.Model("api_mail_logs").Data(data).InsertAndGetId()
		if err != nil {
			return err
		}
		ref := APIRef{LogID: id, MessageID: g.NewVar(data["message_id"]).String(), Recipient: g.NewVar(data["recipient"]).String(), APITemplateID: templateID, GroupID: groupID}
		if err := SnapshotAPIRefTx(ctx, tx, ref); err != nil {
			return err
		}
	}
	return nil
}
