package batch_mail

import (
	"context"
	"errors"
	"fmt"
	"time"

	"billionmail-core/internal/model/entity"
	"billionmail-core/internal/service/mail_service"
	"billionmail-core/internal/service/okwhip/abtracking"
	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/mailhealth"
	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/outboundpolicy"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"golang.org/x/time/rate"
)

// Managed campaigns share a paced release across active tasks in this worker.
var bulkCampaignPace = rate.NewLimiter(5, 1)
var frozenSender = mailprovider.ResolveSender
var frozenDeliver = mailprovider.Deliver
var errFrozenSender = errors.New("群发发件身份已停用或变更")

func (e *TaskExecutor) campaignContent(ctx context.Context, task *entity.EmailTask) (string, error) {
	if !bulkmail.ManagedTask(task.TaskName) {
		template, err := e.getTemplateInfo(ctx, task.TemplateId)
		if err != nil {
			return "", err
		}
		return e.processEmailContent(ctx, template.Content, task), nil
	}
	frozen, err := bulkmail.LoadFrozenCampaign(ctx, g.DB(), int64(task.Id))
	if err != nil {
		return "", err
	}
	e.frozenCampaign = &frozen
	return frozen.HTML, nil
}

func (e *TaskExecutor) sendFrozenCampaign(ctx context.Context, task *entity.EmailTask, recipient *entity.RecipientInfo) *SendResult {
	result := &SendResult{RecipientID: recipient.Id}
	frozen := e.frozenCampaign
	if frozen == nil || !outboundpolicy.HTTPSRouteActive() {
		result.Error = pauseManagedSender(ctx, task.Id)
		return result
	}
	identity, err := frozenSender(frozen.Sender.Email)
	if err != nil || identity != frozen.Sender {
		result.Error = pauseManagedSender(ctx, task.Id)
		return result
	}
	if err := bulkCampaignPace.Wait(ctx); err != nil {
		result.Error = &suppression.LookupError{Err: err}
		return result
	}
	dispatch := fmt.Sprintf("campaign:%d:%d", task.Id, recipient.Id)
	// A paused task can be polled repeatedly. Check before issuing a new
	// U2 token or tracking records. The durable attempt still rechecks both
	// gates after the message is built, in the same transaction as dispatch.
	err = g.DB().Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if e := suppression.AcquireTx(ctx, tx); e != nil {
			return e
		}
		if e := mailhealth.CheckResend(ctx, tx, identity.Email); e != nil {
			return e
		}
		return bulkmail.PreflightDispatchLimit(ctx, tx, dispatch)
	})
	if err != nil {
		if mailprovider.IsLimit(err) {
			result.Error = err
		} else {
			result.Error = &mailprovider.LimitError{Kind: "mail_health", RetryAt: time.Now().Add(time.Minute)}
		}
		return result
	}
	// Continue using U2's scope and receipt. Freeze group and all message
	// fields so template edits or a recovery cannot change an approved draft.
	groupTask := *task
	groupTask.GroupId = frozen.GroupID
	link, err := issueCampaignOneClick(ctx, &groupTask, recipient)
	if err != nil || link == "" {
		result.Error = &suppression.LookupError{Err: errors.Join(err, bulkmail.ErrCampaignPolicy)}
		return result
	}
	localSender := &mail_service.EmailSender{Email: identity.Email}
	messageID, err := mailprovider.ReserveMessageID(ctx, g.DB(), dispatch, localSender.GenerateMessageID)
	if err != nil {
		result.Error = err
		return result
	}
	body := oneClickBody(frozen.HTML, link)
	if frozen.ABVariant == "B" {
		trackingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		links, trackingErr := abtracking.Issue(trackingCtx, g.DB(), link, int64(task.Id), int64(recipient.Id))
		cancel()
		if trackingErr != nil {
			result.Error = &suppression.LookupError{Err: trackingErr}
			return result
		}
		body, err = abtracking.RenderVariantB(body, links)
		if err != nil {
			result.Error = pauseManagedSender(ctx, task.Id)
			return result
		}
	}
	sendCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	providerReceipt, err := frozenDeliver(sendCtx, mailprovider.Mail{
		From: identity.From(), ReplyTo: identity.ReplyTo, To: []string{recipient.Recipient},
		Subject: frozen.Subject, HTML: body,
		Headers:     map[string]string{"List-Unsubscribe": "<" + link + ">", "List-Unsubscribe-Post": "List-Unsubscribe=One-Click"},
		DispatchKey: dispatch, MessageID: messageID, NoRetryAfterRejection: frozen.ABVariant != "",
		BeforeDispatch: func(ctx context.Context, tx gdb.TX) error {
			// This check and the start of the durable attempt commit together.
			// The transaction is released before HTTP, so an opt-out does not
			// have to wait for a provider response already in progress.
			if current, err := frozenSender(identity.Email); err != nil || current != identity {
				return errFrozenSender
			}
			err := bulkmail.CheckCampaignRecipient(ctx, tx, int64(task.Id), int64(recipient.Id), recipient.Recipient)
			if err == nil {
				if err = bulkmail.CheckCampaignDispatchLimit(ctx, tx, dispatch); err != nil {
					return err
				}
				if err = mailhealth.CheckResend(ctx, tx, identity.Email); err == nil || errors.Is(err, mailhealth.ErrHeld) {
					return err
				}
			}
			if suppression.IsSuppressed(err) || errors.Is(err, bulkmail.ErrCampaignPolicy) || errors.Is(err, bulkmail.ErrABRejected) {
				return err
			}
			return &suppression.LookupError{Err: err}
		},
	})
	if err == nil && providerReceipt.ID != "" {
		// A webhook may have arrived before the acceptance committed. Never
		// retry an accepted delivery on a feedback processing failure.
		if matchErr := mailhealth.MatchPending(ctx, g.DB(), providerReceipt.ID); matchErr != nil {
			g.Log().Warning(ctx, "Resend feedback reconciliation pending. Check mail health before continuing.")
		}
	}
	switch {
	case errors.Is(err, mailhealth.ErrHeld):
		// An untouched recipient remains pending. The next check re-reads
		// line and mailbox state, including an administrator's recovery.
		result.Error = &mailprovider.LimitError{Kind: "mail_health", RetryAt: time.Now().Add(time.Minute)}
	case suppression.IsSuppressed(err):
		result.Error = persistSuppressed(ctx, "campaign", int64(recipient.Id), recipient.Recipient, err)
	case errors.Is(err, bulkmail.ErrCampaignPolicy), errors.Is(err, errFrozenSender), errors.Is(err, mailprovider.ErrSender),
		outboundpolicy.IsDisabled(err) && !outboundpolicy.HTTPSRouteActive():
		result.Error = pauseManagedSender(ctx, task.Id)
	case frozen.ABVariant != "" && mailprovider.IsLimit(err):
		// A shared cooldown leaves an untouched recipient pending. A
		// definitive 429 on this A/B dispatch itself must never send again.
		result.Error = abCampaignLimitOutcome(ctx, dispatch, err)
	default:
		result.Error = err
	}
	result.Success = result.Error == nil
	result.MessageID = messageID
	return result
}

func abCampaignLimitOutcome(ctx context.Context, dispatch string, limit error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	state, err := g.DB().GetValue(ctx, "SELECT state FROM okwhip_mail_https_dispatch WHERE dispatch_key=?", dispatch)
	if err == nil && state.String() == "rejected" {
		return bulkmail.ErrABRejected
	}
	return limit
}

func pauseManagedSender(ctx context.Context, id int) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	_, err := g.DB().Exec(ctx, `UPDATE email_tasks SET pause=1,task_process=3,remark=?
 WHERE id=? AND task_process IN (0,1,3)`, errFrozenSender.Error(), id)
	if err != nil {
		return &suppression.LookupError{Err: err}
	}
	return &outboundpolicy.DisabledError{}
}
