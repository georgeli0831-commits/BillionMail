package batch_mail

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"

	"billionmail-core/internal/model/entity"
	"billionmail-core/internal/service/mail_service"
	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/public"
	"billionmail-core/internal/service/warmup"
)

// U1 drains all submitted results even after cancellation. Only unstarted and
// deferred items are reset, so an in-flight SMTP operation is never requeued.
func (e *TaskExecutor) processRecipientBatchU1(ctx context.Context, task *entity.EmailTask, recipients []*entity.RecipientInfo, content string) error {
	results := make(chan *SendResult, len(recipients))
	done := make(chan error, 1)
	go func() { done <- e.processSendResults(context.WithoutCancel(ctx), results) }()
	var workers sync.WaitGroup
	var throttled atomic.Bool
	var stopped error
	unstarted := make([]int, 0)
	for index, recipient := range recipients {
		if throttled.Load() {
			for _, r := range recipients[index:] {
				unstarted = append(unstarted, r.Id)
			}
			break
		}
		if ctx.Err() != nil {
			stopped = &suppression.LookupError{Err: ctx.Err()}
			for _, r := range recipients[index:] {
				unstarted = append(unstarted, r.Id)
			}
			break
		}
		if e.isPaused.Load() {
			select {
			case <-e.resumeChan:
			case <-ctx.Done():
				stopped = &suppression.LookupError{Err: ctx.Err()}
			}
			if stopped != nil {
				for _, r := range recipients[index:] {
					unstarted = append(unstarted, r.Id)
				}
				break
			}
		}
		if err := e.rateController.Wait(ctx); err != nil {
			stopped = &suppression.LookupError{Err: err}
			for _, r := range recipients[index:] {
				unstarted = append(unstarted, r.Id)
			}
			break
		}
		if associated, ok := e.ctx.Value("warmupAssociated").(bool); ok && associated {
			if allow, _, _ := warmup.RateLimiter().Allow(ctx, e.ctx.Value("serverIP").(string), public.GetMailProviderGroup(recipient.Recipient)); !allow {
				unstarted = append(unstarted, recipient.Id)
				continue
			}
		}
		recipient := recipient
		workers.Add(1)
		e.wg.Add(1)
		err := e.pool.Submit(func() {
			defer workers.Done()
			defer e.wg.Done()
			personalized, _ := e.personalizeEmail(ctx, content, task, recipient)
			result := e.sendEmail(ctx, task, recipient, personalized)
			if mailprovider.IsLimit(result.Error) {
				throttled.Store(true)
			} else if !policySendError(result.Error) && !suppression.IsRecipientError(result.Error) {
				e.rateController.RecordSend()
				if result.Success {
					e.sentCount.Add(1)
				} else {
					e.failedCount.Add(1)
				}
			}
			results <- result
		})
		if err != nil {
			workers.Done()
			e.wg.Done()
			results <- &SendResult{RecipientID: recipient.Id, Error: &suppression.LookupError{Err: err}}
		}
	}
	workers.Wait()
	close(results)
	resultErr := <-done
	if err := retryFetched(ctx, unstarted); err != nil {
		if mailprovider.IsLimit(resultErr) {
			return errors.Join(resultErr, err)
		}
		return &suppression.LookupError{Err: err}
	}
	if stopped != nil {
		return stopped
	}
	return resultErr
}

// An executor may supply a local sender transport for isolated SMTP validation.
// Policy stays in sendEmail and EmailSender; a transport cannot bypass it.
func (e *TaskExecutor) dispatchSender(email string) (*mail_service.EmailSender, error) {
	if e.senderFactory != nil {
		return e.senderFactory(email)
	}
	return mail_service.NewEmailSenderWithLocal(email)
}
