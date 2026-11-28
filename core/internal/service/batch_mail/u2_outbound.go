package batch_mail

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"billionmail-core/internal/model/entity"
	"billionmail-core/internal/service/mail_service"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

const oneClickBodyPlaceholder = "__OKWHIP_U2_UNSUBSCRIBE_URL__"

// The template's group is authoritative. The email-only personalization cache
// can contain another membership for the same address and must not choose it.
func apiIssuanceGroup(ctx context.Context, db gdb.DB, api *entity.ApiTemplates) (int, error) {
	if api.GroupId > 0 {
		return api.GroupId, nil
	}
	var group entity.ContactGroup
	if err := db.Model("bm_contact_groups").Ctx(ctx).Where("name", fmt.Sprintf("api_group_%d", api.Id)).Scan(&group); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, &suppression.LookupError{Err: err}
	}
	if group.Id <= 0 {
		return 0, &unsubscribe.ValidationError{Message: "one-click unsubscribe requires an existing API group"}
	}
	return group.Id, nil
}

func apiContactForIssuance(ctx context.Context, api entity.ApiTemplates, cached entity.Contact, recipient string) (entity.Contact, error) {
	if !unsubscribe.Enabled() {
		return cached, nil
	}
	group, err := apiIssuanceGroup(ctx, g.DB(), &api)
	if err != nil {
		return entity.Contact{}, err
	}
	var contact entity.Contact
	if err := g.DB().Model("bm_contacts").Ctx(ctx).Where("email", recipient).Where("group_id", group).Scan(&contact); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return contact, &suppression.LookupError{Err: err}
	}
	// An absent membership never falls back to another group's contact.
	contact.GroupId = group
	return contact, nil
}

func issueAPIOneClick(ctx context.Context, api *entity.ApiTemplates, log ApiMailLog) (string, error) {
	if !unsubscribe.Enabled() {
		return "", nil
	}
	group, err := apiIssuanceGroup(ctx, g.DB(), api)
	if err != nil {
		return "", err
	}
	return issueOneClick(ctx, unsubscribe.Reference{Recipient: log.Recipient, GroupID: int64(group), APITemplateID: int64(api.Id), LogID: log.Id, Provenance: "api-template"})
}

func issueCampaignOneClick(ctx context.Context, task *entity.EmailTask, recipient *entity.RecipientInfo) (string, error) {
	if !unsubscribe.Enabled() {
		return "", nil
	}
	return issueOneClick(ctx, unsubscribe.Reference{Recipient: recipient.Recipient, GroupID: int64(task.GroupId), TaskID: int64(task.Id), ItemID: int64(recipient.Id), Provenance: "campaign"})
}

func issueOneClick(ctx context.Context, ref unsubscribe.Reference) (string, error) {
	link, err := unsubscribe.New(g.DB()).Issue(ctx, ref)
	if err != nil {
		return "", oneClickIssuanceError(err)
	} // immutable metadata fails once, never a pending poison loop
	return link.URL, nil
}

// Called only by the two commercial sending paths, after click tracking. Never
// add these headers in EmailSender.Send: welcome/admin/test mail is exempt.
func setOneClickHeaders(message *mail_service.Message, url string) {
	if url == "" {
		return
	}
	message.SetHeader("List-Unsubscribe", "<"+url+">")
	message.SetHeader("List-Unsubscribe-Post", "List-Unsubscribe=One-Click")
}

func oneClickBody(content, url string) string {
	if url == "" {
		return content
	}
	return strings.ReplaceAll(content, oneClickBodyPlaceholder, url)
}

func oneClickIssuanceError(err error) error {
	if unsubscribe.IsUnavailable(err) {
		return &suppression.LookupError{Err: err}
	}
	return err
}

// This is the real API queue's result boundary; policy/issuance failures before
// SMTP remain pending, while final SMTP outcomes retain their original status.
func deliverQueuedAPI(ctx context.Context, api *entity.ApiTemplates, subject, content string, log ApiMailLog, sender *mail_service.EmailSender) {
	err := sendApiMailWithSender(ctx, api, subject, content, log, sender)
	if err != nil {
		if !apiHandledSendError(err) {
			updateLogStatus(ctx, log.Id, StatusFailed, "Failed to send email: "+err.Error())
		}
		return
	}
	updateLogStatus(ctx, log.Id, StatusSuccess, "")
}
