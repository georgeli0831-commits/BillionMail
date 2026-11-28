package batch_mail

import (
	"context"
	"errors"
	"time"

	"billionmail-core/internal/service/okwhip/suppression"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

const StatusSuppressed = 4
const recipientSuppressed = 3

// A policy lookup never changes pending work into an SMTP failure. Persist the
// terminal refusal and upstream discriminator together; a failed commit defers.
func persistSuppressed(ctx context.Context, kind string, id int64, recipient string, cause error) error {
	var refusal *suppression.ErrSuppressed
	if !errors.As(cause, &refusal) {
		return cause
	}
	err := g.DB().Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := suppression.MarkSuppressedTx(ctx, tx, kind, id, recipient, refusal); err != nil {
			return err
		}
		if kind == "api" {
			_, err := tx.Model("api_mail_logs").Where("id", id).Update(g.Map{"status": StatusSuppressed, "error_message": "SUPPRESSED"})
			return err
		}
		_, err := tx.Model("recipient_info").Where("id", id).Update(g.Map{"is_sent": recipientSuppressed, "sent_time": 0})
		return err
	})
	if err != nil {
		return &suppression.LookupError{Err: err}
	}
	return cause
}

func apiDispatchGuard(ctx context.Context, log ApiMailLog) error {
	if !suppression.Enabled() {
		return nil
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return persistSuppressed(lookupCtx, "api", log.Id, log.Recipient,
		suppression.CheckDispatch(lookupCtx, g.DB(), "api", log.Id, log.Recipient))
}

func policySendError(err error) bool {
	var unavailable *suppression.LookupError
	return suppression.IsSuppressed(err) || errors.As(err, &unavailable)
}

func retryFetched(ctx context.Context, ids []int) error {
	if len(ids) == 0 {
		return nil
	}
	retryCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	_, err := g.DB().Ctx(retryCtx).Model("recipient_info").WhereIn("id", ids).
		Where("is_sent", 2).Update(g.Map{"is_sent": 0})
	return err
}
