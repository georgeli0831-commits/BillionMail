package batch_mail

import (
	"billionmail-core/internal/consts"
	"billionmail-core/internal/model/entity"
	"billionmail-core/internal/service/batch_mail"
	"billionmail-core/internal/service/domains"
	"billionmail-core/internal/service/mail_service"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	"billionmail-core/internal/service/outboundpolicy"
	"database/sql"
	"strings"

	"billionmail-core/internal/service/public"
	"context"
	"fmt"
	"github.com/gogf/gf/v2/errors/gerror"
	"github.com/gogf/gf/v2/frame/g"

	"billionmail-core/api/batch_mail/v1"
)

func (c *ControllerV1) SendTestEmail(ctx context.Context, req *v1.SendTestEmailReq) (res *v1.SendTestEmailRes, err error) {

	res = &v1.SendTestEmailRes{}
	if policyErr := outboundpolicy.RequireMessages(); policyErr != nil {
		res.Code = 503
		res.SetError(policyErr)
		return res, nil
	}
	if req == nil {
		res.Code = 1003
		res.SetError(gerror.New("测试邮件请求无效"))
		return res, nil
	}
	if req.RequireIdentity {
		return sendManagedTestEmail(ctx, req, res), nil
	}
	if suppression.Enabled() {
		if policyErr := suppression.Check(ctx, g.DB(), req.Recipient); policyErr != nil {
			res.Code = 1005
			if suppression.IsSuppressed(policyErr) || suppression.IsRecipientError(policyErr) {
				res.Code = 1003
			}
			res.SetError(policyErr)
			return res, nil
		}
	}
	sender, err := mail_service.NewEmailSenderWithLocal(req.Addresser)
	if err != nil {
		res.Code = 400
		res.SetError(gerror.New(public.LangCtx(ctx, "create email sender failed: : {}", err.Error())))
		return
	}
	defer sender.Close()

	var template entity.EmailTemplate

	err = g.DB().Model("email_templates").
		Where("id", req.TemplateId).
		Scan(&template)

	if err != nil {
		res.Code = 500
		res.SetError(gerror.New(public.LangCtx(ctx, "failed to get template {}", err)))
		return
	}

	if !strings.Contains(template.Content, "{{ UnsubscribeURL . }}") {
		template.Content = public.AddUnsubscribeButton(template.Content)
	}

	content := strings.ReplaceAll(template.Content, "__UNSUBSCRIBE_URL__", "{{ UnsubscribeURL . }}")

	unsubscribeJumpURL := testEmailUnsubscribeURL(req.Recipient, req.TemplateId)

	var contact entity.Contact
	subject := req.Subject
	err = g.DB().Model("bm_contacts").Where("email", req.Recipient).Scan(&contact)
	if err != nil && err != sql.ErrNoRows {
		g.Log().Error(ctx, "Failed to get contact: %v", err)
	}
	if contact.Id != 0 {
		engine := batch_mail.GetTemplateEngine()
		content, err = engine.RenderEmailTemplate(ctx, content, &contact, nil, unsubscribeJumpURL)
		if err != nil {
			res.Code = 500
			res.SetError(gerror.New(public.LangCtx(ctx, "failed to render email content: {}", err)))
			return
		}

		subject, err = engine.RenderEmailTemplate(ctx, subject, &contact, nil, unsubscribeJumpURL)
		if err != nil {
			res.Code = 500
			res.SetError(gerror.New(public.LangCtx(ctx, "failed to render email subject: {}", err)))
			return
		}
	}

	if unsubscribe.Enabled() && contact.Id == 0 {
		content = strings.ReplaceAll(content, "{{ UnsubscribeURL . }}", unsubscribeJumpURL)
	}

	message := mail_service.NewMessage(subject, content)
	message.SetMessageID(sender.GenerateMessageID())

	// send email
	err = sender.SendWithContext(ctx, message, []string{req.Recipient})
	if err != nil {
		if suppression.Enabled() {
			res.Code = 1005
			if suppression.IsSuppressed(err) || suppression.IsRecipientError(err) {
				res.Code = 1003
			}
		}
		res.SetError(gerror.New(public.LangCtx(ctx, "send email to {} failed: {}", req.Recipient, err)))
		return
	}

	_ = public.WriteLog(ctx, public.LogParams{
		Type: consts.LOGTYPE.Task,
		Log:  "Send test email :" + subject + "to" + req.Recipient + " successfully",
	})

	res.SetSuccess(public.LangCtx(ctx, "send email successfully"))
	return
}

func testEmailUnsubscribeURL(recipient string, templateID int) string {
	// Preview links are deliberately inert and never create an opt-out token.
	if unsubscribe.Enabled() {
		return "https://unsubscribe-preview.invalid/preview"
	}
	jwtToken, _ := batch_mail.GenerateUnsubscribeJWT(recipient, templateID, 0, 0)
	domain := domains.GetBaseURL()
	unsubscribeURL := fmt.Sprintf("%s/api/unsubscribe", domain)
	groupURL := fmt.Sprintf("%s/api/unsubscribe/user_group", domain)
	return fmt.Sprintf("%s/unsubscribe.html?jwt=%s&email=%s&url_type=%s&url_unsubscribe=%s", domain, jwtToken, recipient, groupURL, unsubscribeURL)
}
