package batch_mail

import (
	v1 "billionmail-core/api/batch_mail/v1"
	"billionmail-core/internal/service/mail_service"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/internal/service/okwhip/sso"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/outboundpolicy"
	"billionmail-core/internal/service/rbac"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/errors/gerror"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/google/uuid"
)

const testBatchMax = 3

var (
	errTestBatchDenied  = errors.New("仅管理员可以在当前后台确认批量测试")
	errTestBatchInvalid = errors.New("请确认本次批量测试，输入 2 至 3 个不同的有效邮箱并核对已保存的模板")
	errTestBatchChanged = errors.New("此测试批次已绑定原确认内容，请保留上一批次核对投递结果")
)

type testBatchRecipient struct{ address, dispatchKey string }

func (c *ControllerV1) SendTestEmailBatch(ctx context.Context, req *v1.SendTestEmailBatchReq) (*v1.SendTestEmailBatchRes, error) {
	res := &v1.SendTestEmailBatchRes{}
	fail := func(code int, message error) (*v1.SendTestEmailBatchRes, error) {
		res.Code = code
		res.SetError(message)
		return res, nil
	}
	r := g.RequestFromCtx(ctx)
	if r == nil {
		return fail(403, errTestBatchDenied)
	}
	r.Response.Header().Set("Cache-Control", "no-store")
	r.Response.Header().Set("Referrer-Policy", "no-referrer")
	actor := r.GetCtxVar("accountId").Int64()
	if actor <= 0 || !testBatchJSONPost(r) {
		return fail(403, errTestBatchDenied)
	}
	session, err := rbac.JWT().ParseTokenByRequest(r)
	if err != nil || !isTestBatchSession(session, actor) {
		return fail(403, errTestBatchDenied)
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	db := g.DB()
	roles, err := authz.ActiveRoles(ctx, db, actor)
	if err != nil || !authz.HasRole(roles, "admin") {
		return fail(403, errTestBatchDenied)
	}
	if !outboundpolicy.HTTPSRouteActive() || !suppression.Enabled() {
		return fail(1007, gerror.New("HTTPS 测试投递暂不可用，请核对发件服务设置"))
	}
	batchKey, subject, recipients, err := prepareTestBatch(actor, req)
	if err != nil {
		return fail(1003, err)
	}
	identity, err := mailprovider.ResolveSender(req.Addresser)
	if err != nil {
		return fail(1007, gerror.New("发件身份不可用，请选择已配置的 HTTPS 发件人"))
	}
	row, err := db.GetOne(ctx, "SELECT content FROM email_templates WHERE id=?", req.TemplateId)
	if err != nil || row.IsEmpty() {
		return fail(1003, gerror.New("找不到本次确认的邮件模板"))
	}
	content, code, message := managedTestContent(row["content"].String(), req.TemplateSHA256)
	if code != 0 {
		return fail(code, gerror.New(message))
	}
	if len(content) >= mailprovider.MaxBody {
		return fail(1003, gerror.New("测试邮件正文过大"))
	}

	addresses := make([]string, 0, len(recipients))
	for _, recipient := range recipients {
		addresses = append(addresses, recipient.address)
	}
	// Bind every recipient and all preview fields before the first provider
	// request. A retry can never add, remove or change a mailbox in this batch.
	bound, err := json.Marshal(struct {
		Sender         mailprovider.SenderIdentity
		Subject        string
		TemplateSHA256 string
		TemplateID     int
		Recipients     []string
	}{identity, subject, req.TemplateSHA256, req.TemplateId, addresses})
	if err != nil {
		return fail(1003, errTestBatchInvalid)
	}
	blocked, err := registerTestBatch(ctx, db, batchKey, testBatchHash(bound), addresses)
	if errors.Is(err, errTestBatchChanged) {
		return fail(1006, err)
	}
	if err != nil {
		return fail(1005, gerror.New("测试名单或批次编号暂时无法核对"))
	}

	results := deliverTestBatch(ctx, recipients, blocked, func(ctx context.Context, recipient testBatchRecipient) v1.TestEmailBatchRecipient {
		return sendTestBatchRecipient(ctx, db, recipient, identity, subject, content)
	}, func(ctx context.Context, recipient testBatchRecipient, fallback v1.TestEmailBatchRecipient) v1.TestEmailBatchRecipient {
		return testBatchReadReceipt(ctx, db, recipient, fallback)
	})
	res.Data = v1.TestEmailBatchData{RequestID: req.RequestID, Results: results}
	res.SetSuccess("批量测试结果已返回")
	return res, nil
}

func isTestBatchSession(claims *rbac.JWTCustomClaims, accountID int64) bool {
	return claims != nil && !claims.ApiToken && claims.Subject == "access_token" &&
		accountID > 0 && claims.AccountId == accountID
}

func testBatchJSONPost(r *ghttp.Request) bool {
	origin, err := sso.PublicURL()
	if err != nil || r.Method != http.MethodPost || r.Header.Get("X-Okwhip-Login") != "1" {
		return false
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		return false
	}
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && contentType == "application/json" && r.Header.Get("Origin") == origin
}

func testBatchHash(raw []byte) string {
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:])
}

func prepareTestBatch(actor int64, req *v1.SendTestEmailBatchReq) (string, string, []testBatchRecipient, error) {
	if req == nil || !req.Confirmed || req.TemplateId <= 0 || len(req.TemplateSHA256) != 64 ||
		len(req.Addresser) > 320 || len(req.Recipients) < 2 || len(req.Recipients) > testBatchMax {
		return "", "", nil, errTestBatchInvalid
	}
	if _, err := hex.DecodeString(req.TemplateSHA256); err != nil {
		return "", "", nil, errTestBatchInvalid
	}
	key, err := uuid.Parse(req.RequestID)
	subject := strings.TrimSpace(req.Subject)
	if err != nil || key == uuid.Nil || key.String() != req.RequestID || subject == "" ||
		len(subject) > 998 || strings.ContainsFunc(req.Subject, unicode.IsControl) {
		return "", "", nil, errTestBatchInvalid
	}
	batchKey := testBatchHash([]byte(fmt.Sprintf("%d:%s", actor, key)))
	recipients := make([]testBatchRecipient, 0, len(req.Recipients))
	seen := make(map[string]bool, len(req.Recipients))
	for _, raw := range req.Recipients {
		address := strings.TrimSpace(raw)
		canonical, err := suppression.Normalize("email", address)
		if err != nil || strings.ContainsFunc(raw, unicode.IsControl) || seen[canonical] {
			return "", "", nil, errTestBatchInvalid
		}
		seen[canonical] = true
		dispatch := mailprovider.TestBatchDispatchPrefix + testBatchHash([]byte(batchKey+"\n"+canonical))
		recipients = append(recipients, testBatchRecipient{address: address, dispatchKey: dispatch})
	}
	return batchKey, subject, recipients, nil
}

func registerTestBatch(ctx context.Context, db gdb.DB, batchKey, confirmation string, recipients []string) (map[string]*suppression.ErrSuppressed, error) {
	var blocked map[string]*suppression.ErrSuppressed
	err := db.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if _, err := tx.Exec(`INSERT INTO okwhip_mail_test_batches(batch_key,confirmation_hash,created_at)
 VALUES (?,?,?) ON CONFLICT (batch_key) DO NOTHING`, batchKey, confirmation, time.Now().Unix()); err != nil {
			return err
		}
		value, err := tx.GetValue("SELECT confirmation_hash FROM okwhip_mail_test_batches WHERE batch_key=?", batchKey)
		if err != nil {
			return err
		}
		if value.String() != confirmation {
			return errTestBatchChanged
		}
		blocked, err = suppression.GuardTx(ctx, tx, recipients)
		return err
	})
	return blocked, err
}

func deliverTestBatch(ctx context.Context, recipients []testBatchRecipient, blocked map[string]*suppression.ErrSuppressed,
	send func(context.Context, testBatchRecipient) v1.TestEmailBatchRecipient,
	read func(context.Context, testBatchRecipient, v1.TestEmailBatchRecipient) v1.TestEmailBatchRecipient) []v1.TestEmailBatchRecipient {
	results := make([]v1.TestEmailBatchRecipient, 0, len(recipients))
	skipRemaining := len(blocked) != 0
	for _, recipient := range recipients {
		if skipRemaining || ctx.Err() != nil {
			fallback := v1.TestEmailBatchRecipient{Recipient: recipient.address, Status: "not_attempted", Message: "本轮未尝试投递"}
			if blocked[recipient.address] != nil {
				fallback.Status, fallback.Message = "blocked", "邮箱在禁止联系名单中"
			}
			results = append(results, read(ctx, recipient, fallback))
			continue
		}
		outcome := send(ctx, recipient)
		results = append(results, outcome)
		skipRemaining = outcome.Status == "blocked" || outcome.Status == "not_attempted"
	}
	return results
}

func sendTestBatchRecipient(ctx context.Context, db gdb.DB, recipient testBatchRecipient, identity mailprovider.SenderIdentity,
	subject, content string) v1.TestEmailBatchRecipient {
	attempt, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	outcome := v1.TestEmailBatchRecipient{Recipient: recipient.address}
	sender := &mail_service.EmailSender{Email: identity.Email}
	messageID, err := mailprovider.ReserveMessageID(attempt, db, recipient.dispatchKey, sender.GenerateMessageID)
	if err != nil {
		outcome.Status, outcome.Message = "not_attempted", "暂时无法保存测试邮件编号"
		return testBatchReadReceipt(ctx, db, recipient, outcome)
	}
	result, err := mailprovider.Deliver(attempt, mailprovider.Mail{
		From: identity.From(), ReplyTo: identity.ReplyTo, To: []string{recipient.address},
		Subject: subject, HTML: content, DispatchKey: recipient.dispatchKey, MessageID: messageID,
		BeforeDispatch: func(ctx context.Context, tx gdb.TX) error {
			return suppression.CheckTx(ctx, tx, recipient.address)
		},
	})
	switch {
	case err == nil:
		outcome.Status, outcome.ProviderID = "accepted", result.ID
		return outcome
	case suppression.IsSuppressed(err):
		outcome.Status, outcome.Message = "blocked", "邮箱在禁止联系名单中"
	case errors.Is(err, mailprovider.ErrRejected):
		outcome.Status, outcome.Message = "failed", "邮件服务明确拒绝了本次投递"
	default:
		var limit *mailprovider.LimitError
		switch {
		case errors.As(err, &limit):
			outcome.Status, outcome.Message = "not_attempted", "邮件服务暂时限流或发送额度不足"
		case outboundpolicy.IsDisabled(err):
			outcome.Status, outcome.Message = "not_attempted", "HTTPS 投递暂不可用"
		default:
			outcome.Status, outcome.Message = "unknown", "投递结果未确认，请保留原测试批次核对"
		}
	}
	return testBatchReadReceipt(ctx, db, recipient, outcome)
}

// Preserve an earlier acceptance or uncertain attempt when a later
// suppression or provider outage prevents retrying this batch.
func testBatchReadReceipt(ctx context.Context, db gdb.DB, recipient testBatchRecipient, fallback v1.TestEmailBatchRecipient) v1.TestEmailBatchRecipient {
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	row, err := db.GetOne(readCtx, "SELECT state,provider_id FROM okwhip_mail_https_dispatch WHERE dispatch_key=?", recipient.dispatchKey)
	if err != nil {
		return v1.TestEmailBatchRecipient{Recipient: recipient.address, Status: "unknown", Message: "暂时无法核对投递记录"}
	}
	switch row["state"].String() {
	case "accepted":
		return v1.TestEmailBatchRecipient{Recipient: recipient.address, Status: "accepted", ProviderID: row["provider_id"].String()}
	case "sending", "unknown":
		return v1.TestEmailBatchRecipient{Recipient: recipient.address, Status: "unknown", Message: "投递结果未确认，请保留原测试批次核对"}
	default:
		return fallback
	}
}
