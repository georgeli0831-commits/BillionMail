package batch_mail

import (
	"context"
	"errors"
	"fmt"
	"time"

	"billionmail-core/internal/model/entity"
	"billionmail-core/internal/service/mail_service"
	"billionmail-core/internal/service/okwhip/bulkmail"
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
		result.Error = &outboundpolicy.DisabledError{}
		return result
	}
	identity, err := frozenSender(frozen.Sender.Email)
	if err != nil || identity != frozen.Sender {
		result.Error = &outboundpolicy.DisabledError{}
		return result
	}
	if err := bulkCampaignPace.Wait(ctx); err != nil {
		result.Error = &suppression.LookupError{Err: err}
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
	dispatch := fmt.Sprintf("campaign:%d:%d", task.Id, recipient.Id)
	localSender := &mail_service.EmailSender{Email: identity.Email}
	messageID, err := mailprovider.ReserveMessageID(ctx, g.DB(), dispatch, localSender.GenerateMessageID)
	if err != nil {
		result.Error = err
		return result
	}
	sendCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	var sendErr error
	err = g.DB().Transaction(sendCtx, func(ctx context.Context, tx gdb.TX) error {
		// Keep the shared opt-out lock through the provider dispatch. A
		// withdrawal that commits first is observed here on every attempt.
		if err := bulkmail.CheckCampaignRecipient(ctx, tx, int64(task.Id), int64(recipient.Id), recipient.Recipient); err != nil {
			return err
		}
		// The provider ledger must commit its reservation independently. Its
		// completion write uses a separate connection after the HTTP request.
		providerCtx := gdb.WithoutTX(ctx, g.DB().GetGroup())
		_, sendErr = frozenDeliver(providerCtx, mailprovider.Mail{
			From: identity.From(), ReplyTo: identity.ReplyTo, To: []string{recipient.Recipient},
			Subject: frozen.Subject, HTML: oneClickBody(frozen.HTML, link),
			Headers:     map[string]string{"List-Unsubscribe": "<" + link + ">", "List-Unsubscribe-Post": "List-Unsubscribe=One-Click"},
			DispatchKey: dispatch, MessageID: messageID,
		})
		return nil
	})
	if err != nil {
		switch {
		case suppression.IsSuppressed(err):
			result.Error = persistSuppressed(ctx, "campaign", int64(recipient.Id), recipient.Recipient, err)
		case errors.Is(err, bulkmail.ErrCampaignPolicy):
			result.Error = &outboundpolicy.DisabledError{}
		default:
			result.Error = &suppression.LookupError{Err: err}
		}
		return result
	}
	result.Error = sendErr
	result.Success = sendErr == nil
	result.MessageID = messageID
	return result
}
