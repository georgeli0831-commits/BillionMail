package batch_mail

import (
	"billionmail-core/internal/service/outboundpolicy"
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
	if err := outboundpolicy.RequireMessages(); err != nil {
		return err
	}

	if !suppression.Enabled() {
		return nil
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return persistAPIDispatchError(lookupCtx, log,
		suppression.CheckDispatch(lookupCtx, g.DB(), "api", log.Id, log.Recipient))
}

func policySendError(err error) bool {
	var unavailable *suppression.LookupError
	return outboundpolicy.IsDisabled(err) || suppression.IsSuppressed(err) || errors.As(err, &unavailable)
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

// Invalid stored recipients fail once through the existing API failure status.
// An inability to persist that terminal result is still retryable storage work.
func persistAPIDispatchError(ctx context.Context, log ApiMailLog, cause error) error {
	if !suppression.IsRecipientError(cause) {
		return persistSuppressed(ctx, "api", log.Id, log.Recipient, cause)
	}
	_, err := g.DB().Ctx(ctx).Model("api_mail_logs").Where("id", log.Id).Where("status", StatusPending).
		Update(g.Map{"status": StatusFailed, "error_message": cause.Error(), "send_time": time.Now().Unix()})
	if err != nil {
		return &suppression.LookupError{Err: err}
	}
	return cause
}

func apiHandledSendError(err error) bool {
	return policySendError(err) || suppression.IsRecipientError(err)
}

// Only a RecipientError proves SMTP was never attempted, making these pending
// rows safe to retry after a terminal-write failure. Ordinary SMTP results retain
// their original persistence flow to avoid replaying an uncertain delivery.
func (e *TaskExecutor) finishInvalidRecipient(ctx context.Context, id int) error {
	writeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	result, err := g.DB().Ctx(writeCtx).Model("recipient_info").Where("id", id).WhereIn("is_sent", []int{0, 2}).
		Update(g.Map{"is_sent": 1, "sent_time": time.Now().Unix()})
	if err != nil {
		if retryErr := retryFetched(ctx, []int{id}); retryErr != nil {
			return &suppression.LookupError{Err: retryErr}
		}
		return &suppression.LookupError{Err: err}
	}
	count, err := result.RowsAffected()
	if err != nil {
		return &suppression.LookupError{Err: err}
	}
	if count > 0 {
		e.failedCount.Add(count)
		if e.rateController != nil {
			e.rateController.RecordSend()
		}
	}
	return nil
}
