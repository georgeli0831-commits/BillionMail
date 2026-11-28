package webhook

import (
	"context"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

// CaptureContactMutationTx locks the exact mutation targets before their active
// field changes. The caller must update those same targets in this transaction.
func CaptureContactMutationTx(ctx context.Context, tx gdb.TX, targets *gdb.Model, newActive int) error {
	if !Enabled() || newActive != 0 {
		return nil
	}
	rows, err := targets.Clone().Ctx(ctx).Fields("id,active").Order("id").LockUpdate().All()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	for _, row := range rows {
		if err := CaptureUnsubscribeTx(ctx, tx, row["id"].Int64(), row["active"].Int(), newActive, now); err != nil {
			return err
		}
	}
	return nil
}

// ReplaceContactGroupsTx retains existing relation IDs so editing an active
// field records a real transition and later re-subscriptions retain generation.
// Called only by the enabled path of the legacy relation editor.
func ReplaceContactGroupsTx(ctx context.Context, tx gdb.TX, email string, groups []int, active int, attribs map[string]string, status int) error {
	rows, err := tx.Model("bm_contacts").Ctx(ctx).Where("email", email).Order("id").LockUpdate().All()
	if err != nil {
		return err
	}
	desired := make(map[int]bool, len(groups))
	for _, group := range groups {
		desired[group] = true
	}
	retained := make(map[int]bool, len(groups))
	now := time.Now().UTC()
	for _, row := range rows {
		id, group := row["id"].Int64(), row["group_id"].Int()
		if !desired[group] {
			if _, err := tx.Model("bm_contacts").Where("id", id).Delete(); err != nil {
				return err
			}
			continue
		}
		if err := CaptureUnsubscribeTx(ctx, tx, id, row["active"].Int(), active, now); err != nil {
			return err
		}
		if _, err := tx.Model("bm_contacts").Where("id", id).Data(g.Map{"active": active, "attribs": attribs, "status": status}).Update(); err != nil {
			return err
		}
		retained[group] = true
	}
	for _, group := range groups {
		if retained[group] {
			continue
		}
		if _, err := tx.Model("bm_contacts").Data(g.Map{"email": email, "group_id": group, "active": active, "attribs": attribs, "status": status, "create_time": now.Unix()}).Insert(); err != nil {
			return err
		}
		retained[group] = true
	}
	return nil
}
