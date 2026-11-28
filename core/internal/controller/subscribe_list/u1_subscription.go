package subscribe_list

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"billionmail-core/internal/model/entity"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/webhook"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

func subscriptionTransaction(email string, run func(context.Context, gdb.TX) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return g.DB().Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppression.CheckTx(ctx, tx, email); err != nil {
			return err
		}
		return run(ctx, tx)
	})
}

func activateSubscriptionU1(email string, group, status int) error {
	return subscriptionTransaction(email, func(ctx context.Context, tx gdb.TX) error {
		_, err := tx.Model("bm_contacts").Where("email", email).Where("group_id", group).Update(g.Map{"status": status, "active": 1})
		return err
	})
}

func upsertSubscriptionU1(email string, group int, attribs map[string]string, status int) error {
	return subscriptionTransaction(email, func(ctx context.Context, tx gdb.TX) error {
		var contact entity.Contact
		if err := tx.Model("bm_contacts").Where("email", email).Where("group_id", group).Scan(&contact); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if contact.Id == 0 {
			_, err := tx.Model("bm_contacts").Insert(g.Map{"email": email, "group_id": group, "status": status, "attribs": attribs})
			return err
		}
		if webhook.Enabled() {
			if err := webhook.CaptureContactMutationTx(ctx, tx, tx.Model("bm_contacts").Where("id", contact.Id), contact.Active); err != nil {
				return err
			}
		}
		_, err := tx.Model("bm_contacts").Where("id", contact.Id).Update(g.Map{"status": status, "attribs": attribs})
		return err
	})
}
