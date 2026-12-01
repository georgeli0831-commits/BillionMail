package batch_mail

import (
	"billionmail-core/api/batch_mail/v1"
	"billionmail-core/internal/controller/subscribe_list"
	"billionmail-core/internal/model/entity"
	"billionmail-core/internal/service/batch_mail"
	"billionmail-core/internal/service/domains"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	"billionmail-core/internal/service/okwhip/unsubscribe_contacts"
	"billionmail-core/internal/service/outboundpolicy"
	"billionmail-core/internal/service/public"
	"context"
	"fmt"
	"github.com/gogf/gf/os/gtimer"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/errors/gerror"
	"github.com/gogf/gf/v2/frame/g"
	"strings"
	"time"
)

func (c *ControllerV1) UnsubscribeNew(ctx context.Context, req *v1.UnsubscribeNewReq) (res *v1.UnsubscribeNewRes, err error) {
	res = &v1.UnsubscribeNewRes{}

	claims, err := batch_mail.VerifyExistingUnsubscribeJWT(ctx, req.Jwt)
	if err != nil {
		markUnavailableUnsubscribe(ctx, err)
		res.SetError(gerror.New(public.LangCtx(ctx, "Invalid token")))
		return
	}

	if claims.Email == "" {
		res.SetError(gerror.New(public.LangCtx(ctx, "Email address is required")))
		return
	}

	if claims.GroupId <= 0 {
		res.SetError(gerror.New(public.LangCtx(ctx, "Invalid group information")))
		return
	}

	var groupInfo entity.ContactGroup

	err = g.DB().Model("bm_contact_groups").
		Where("id", claims.GroupId).
		Scan(&groupInfo)
	if err != nil {
		markUnavailableUnsubscribe(ctx, err)
		res.SetError(gerror.New(public.LangCtx(ctx, "Failed to get group information")))
		return
	}

	if groupInfo.Id == 0 {
		res.SetError(gerror.New(public.LangCtx(ctx, "Group not found")))
		return
	}

	changed := false
	err = g.DB().Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		mutation := func(ctx context.Context, tx gdb.TX, ref unsubscribe.Reference) error {
			var updateErr error
			changed, updateErr = unsubscribe_contacts.ApplyGroupsChanged(ctx, tx, claims.Email, []int64{int64(claims.GroupId)}, int64(claims.TemplateId), int64(claims.TaskId), !unsubscribe.Enabled())
			return updateErr
		}
		if unsubscribe.Enabled() {
			_, err := unsubscribe.ApplyLegacyTx(ctx, tx, unsubscribe.Reference{Recipient: claims.Email, GroupID: int64(claims.GroupId), TaskID: int64(claims.TaskId), APITemplateID: int64(claims.TemplateId), Provenance: "legacy"}, mutation)
			return err
		}
		return mutation(ctx, tx, unsubscribe.Reference{})
	})

	if err != nil {
		markUnavailableUnsubscribe(ctx, err)
		res.SetError(gerror.New(public.LangCtx(ctx, "Failed to process unsubscribe request")))
		return
	}

	hostUrl := domains.GetBaseURL()

	if outboundpolicy.MessagesEnabled() && groupInfo.SendUnsubscribeEmail == 1 && (!unsubscribe.Enabled() || changed) {
		if groupInfo.UnsubscribeMailHtml == "" {
			//groupInfo.UnsubscribeMailHtml, _ = readTemplateUnsubscribeFiles()
			groupInfo.UnsubscribeMailHtml, _ = subscribe_list.GetDefaultTemplate(3)
		}
		if groupInfo.UnsubscribeSubject == "" {
			groupInfo.UnsubscribeSubject = "You're unsubscribed"
		}

		if strings.Contains(groupInfo.UnsubscribeMailHtml, "{{ ResubscribeLink . }}") {

			confirmToken := subscribe_list.GenerateConfirmToken(claims.Email, groupInfo.Token)
			subscribeURL := fmt.Sprintf("%s/api/subscribe/confirm?token=%s&email=%s", hostUrl, confirmToken, claims.Email)
			groupInfo.UnsubscribeMailHtml = strings.ReplaceAll(groupInfo.UnsubscribeMailHtml, "{{ ResubscribeLink . }}", subscribeURL)
		}

		gtimer.AddOnce(500*time.Millisecond, func() {
			sendErr := subscribe_list.SendMail(ctx, groupInfo.UnsubscribeMailHtml, claims.Email, groupInfo.UnsubscribeSubject, "")
			if sendErr != nil {
				g.Log().Warning(ctx, "Unsubscribe notice delivery failed")
				return
			}
		})
	}

	res.Data = v1.UnsubscribeResult{
		Email:       claims.Email,
		GroupName:   groupInfo.Name,
		RedirectUrl: groupInfo.UnsubscribeRedirectUrl,
	}

	res.SetSuccess(public.LangCtx(ctx, "You have been successfully unsubscribed"))
	return
}
