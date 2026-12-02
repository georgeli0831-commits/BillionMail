package batch_mail

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	v1 "billionmail-core/api/batch_mail/v1"
	"billionmail-core/internal/service/mail_service"
	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/outboundpolicy"
	"github.com/gogf/gf/v2/errors/gerror"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/google/uuid"
)

func sendManagedTestEmail(ctx context.Context, req *v1.SendTestEmailReq, res *v1.SendTestEmailRes) *v1.SendTestEmailRes {
	fail := func(code int, message string) *v1.SendTestEmailRes {
		res.Code = code
		res.SetError(gerror.New(message))
		return res
	}
	if !outboundpolicy.HTTPSRouteActive() || !suppression.Enabled() {
		return fail(1007, "HTTPS 测试投递暂不可用，请核对发件服务设置")
	}
	request := g.RequestFromCtx(ctx)
	key, err := uuid.Parse(req.RequestID)
	if request == nil || request.GetCtxVar("accountId").Int64() <= 0 || err != nil || key == uuid.Nil || key.String() != req.RequestID ||
		len(req.TemplateSHA256) != 64 || req.TemplateId <= 0 || len(req.Recipient) > 320 {
		return fail(1003, "测试预览信息无效，请重新核对")
	}
	identity, err := mailprovider.ResolveSender(req.Addresser)
	if err != nil {
		return fail(1007, "发件身份不可用，请选择已配置的 HTTPS 发件人")
	}
	recipient := strings.TrimSpace(req.Recipient)
	if err := suppression.Check(ctx, g.DB(), recipient); err != nil {
		if suppression.IsSuppressed(err) || suppression.IsRecipientError(err) {
			return fail(1003, "收件邮箱无效或在禁止联系名单中")
		}
		return fail(1005, "收件许可核对暂不可用")
	}
	row, err := g.DB().GetOne(ctx, "SELECT content FROM email_templates WHERE id=?", req.TemplateId)
	if err != nil || row.IsEmpty() {
		return fail(1003, "找不到本次确认的邮件模板")
	}
	content, code, message := managedTestContent(row["content"].String(), req.TemplateSHA256)
	if code != 0 {
		return fail(code, message)
	}
	// A preview confirmation is a single logical test, including safe retries
	// when the caller loses the server response.
	event := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", request.GetCtxVar("accountId").Int64(), key)))
	dispatch := "manual-test:" + hex.EncodeToString(event[:])
	testSender := &mail_service.EmailSender{Email: identity.Email}
	messageID, err := mailprovider.ReserveMessageID(ctx, g.DB(), dispatch, testSender.GenerateMessageID)
	if err != nil {
		return fail(1005, "测试邮件编号暂时无法保存，请保留原预览重试")
	}
	timeout, cancel := context.WithTimeout(ctx, 38*time.Second)
	defer cancel()
	result, err := mailprovider.Deliver(timeout, mailprovider.Mail{
		From: identity.From(), ReplyTo: identity.ReplyTo, To: []string{recipient},
		Subject: req.Subject, HTML: content, DispatchKey: dispatch, MessageID: messageID,
	})
	if err != nil {
		return fail(1005, err.Error())
	}
	res.Data = map[string]string{"provider_id": result.ID}
	res.SetSuccess("测试邮件已被邮件服务接收")
	return res
}

func managedTestContent(content, expected string) (string, int, string) {
	hash := sha256.Sum256([]byte(content))
	if len(content) == 0 || hex.EncodeToString(hash[:]) != expected {
		return "", 1006, "邮件模板已变化，请重新预览"
	}
	content = strings.NewReplacer("{{ UnsubscribeURL . }}", "https://unsubscribe-preview.invalid/preview",
		"__UNSUBSCRIBE_URL__", "https://unsubscribe-preview.invalid/preview").Replace(content)
	if strings.Contains(content, "{{") {
		return "", 1003, "测试邮件需要静态正文，请先将动态变量替换为样例文字"
	}
	return content, 0, ""
}
