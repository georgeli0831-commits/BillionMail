package outreach

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"billionmail-core/internal/service/okwhip/mailhealth"
	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/database/gdb"
)

// Reconcile records an owner's independent verification of a stale SMTP
// attempt. It never connects to a provider, triggers delivery or changes a
// mailbox, suppression or consent. The original reference remains reserved.
func Reconcile(ctx context.Context, db gdb.DB, actor int64, in mailhealth.Event) (bool, error) {
	if actor <= 0 || db == nil || in.Line != mailhealth.Outreach || in.Note != "" ||
		in.Reference == "" || len(in.Reference) > 200 || strings.TrimSpace(in.Reference) != in.Reference ||
		!validText(in.Reference, 1, 200, false) ||
		(in.Kind != "verified_sent" && in.Kind != "verified_unsent") {
		return false, mailhealth.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		// Use the same lock order as admission and finish. A live attempt or a
		// competing manual decision cannot be overwritten by a stale form.
		if err := suppression.AcquireTx(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.Ctx(ctx).Exec("SELECT pg_advisory_xact_lock(?)", pacingLock); err != nil {
			return err
		}
		now := time.Now().UTC()
		row, err := tx.Ctx(ctx).GetOne(`SELECT id,state,scheduled_at FROM okwhip_outreach_deliveries
 WHERE reference=? AND state IN ('sending','unknown') AND scheduled_at>0 AND scheduled_at<=?
 AND jsonb_typeof(evidence)='object' AND (evidence->'reconciliation') IS NULL FOR UPDATE`,
			in.Reference, now.Add(-10*time.Minute).Unix())
		if err != nil {
			return err
		}
		if row.IsEmpty() {
			return mailhealth.ErrInvalid
		}
		newState, sentAt := "rejected", int64(0)
		if in.Kind == "verified_sent" {
			newState, sentAt = "accepted", row["scheduled_at"].Int64()
		}
		audit, err := json.Marshal(map[string]any{
			"actor": actor, "stamp": now.Unix(), "previous_state": row["state"].String(), "kind": in.Kind,
		})
		if err != nil {
			return err
		}
		result, err := tx.Ctx(ctx).Exec(`UPDATE okwhip_outreach_deliveries SET state=?,sent_at=?,
 evidence=jsonb_set(evidence,'{reconciliation}',CAST(? AS jsonb),true)
 WHERE id=? AND state=?`, newState, sentAt, string(audit), row["id"].Int64(), row["state"].String())
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed != 1 {
			return mailhealth.ErrInvalid
		}
		return nil
	})
	return err == nil, err
}
