package okwhip_sourcing

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"time"

	v1 "billionmail-core/api/okwhip_sourcing/v1"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/sso"
	"billionmail-core/internal/service/okwhip/strictjson"
	"billionmail-core/internal/service/rbac"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

type abStatusInput struct {
	ID int64 `json:"id"`
}

type abStatus struct {
	Enabled bool            `json:"enabled"`
	Run     *bulkmail.ABRun `json:"run,omitempty"`
}

func (c *ControllerV1) MailABStatus(ctx context.Context, _ *v1.MailABStatusReq) (*v1.Response, error) {
	return abBrowser(ctx, func(ctx context.Context, db gdb.DB, actor int64, in abStatusInput) (abStatus, error) {
		status := abStatus{Enabled: bulkmail.ABConfigured()}
		if !status.Enabled && in.ID == 0 {
			return status, nil
		}
		run, err := bulkmail.GetAB(ctx, db, actor, in.ID)
		if errors.Is(err, bulkmail.ErrABRun) && in.ID == 0 {
			return status, nil
		}
		if err == nil {
			status.Run = &run
		}
		return status, err
	})
}

func (c *ControllerV1) MailABPrepare(ctx context.Context, _ *v1.MailABPrepareReq) (*v1.Response, error) {
	return abBrowser(ctx, bulkmail.PrepareAB)
}

type abPreviewInput struct {
	RunID   int64  `json:"run_id"`
	Variant string `json:"variant"`
}

func (c *ControllerV1) MailABPreview(ctx context.Context, _ *v1.MailABPreviewReq) (*v1.Response, error) {
	return abBrowser(ctx, func(ctx context.Context, db gdb.DB, actor int64, in abPreviewInput) (bulkmail.ABPreview, error) {
		return bulkmail.ABDetails(ctx, db, actor, in.RunID, in.Variant)
	})
}

func (c *ControllerV1) MailABQueue(ctx context.Context, _ *v1.MailABQueueReq) (*v1.Response, error) {
	return abBrowser(ctx, bulkmail.QueueAB)
}

func (c *ControllerV1) MailABProof(ctx context.Context, _ *v1.MailABProofReq) (*v1.Response, error) {
	return abBrowser(ctx, bulkmail.ConfirmABProof)
}

func (c *ControllerV1) MailABClose(ctx context.Context, _ *v1.MailABCloseReq) (*v1.Response, error) {
	return abBrowser(ctx, bulkmail.ConfirmABClose)
}

func abBrowser[I, O any](ctx context.Context, operation func(context.Context, gdb.DB, int64, I) (O, error)) (*v1.Response, error) {
	res := &v1.Response{}
	fail := func(code int, message string) (*v1.Response, error) {
		res.Code = code
		res.SetError(errors.New(message))
		return res, nil
	}
	request := g.RequestFromCtx(ctx)
	if request == nil {
		return fail(403, "仅允许通过当前后台会话核对 A/B 投递")
	}
	request.Response.Header().Set("Cache-Control", "no-store")
	request.Response.Header().Set("Referrer-Policy", "no-referrer")
	actor := request.GetCtxVar("accountId").Int64()
	session, err := rbac.JWT().ParseTokenByRequest(request)
	if err != nil || session == nil || session.ApiToken || session.Subject != "access_token" ||
		session.AccountId != actor || actor <= 0 || !abSameOriginJSON(request) {
		return fail(403, "仅允许通过当前后台会话核对 A/B 投递")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	db := g.DB()
	roles, err := authz.ActiveRoles(ctx, db, actor)
	if err != nil || !authz.HasRole(roles, "admin") {
		return fail(403, "仅管理员可以核对 A/B 投递")
	}
	var input I
	body := request.GetBody()
	if len(body) > 48*1024 || strictjson.Decode(body, &input) != nil {
		return fail(1003, "A/B 请求内容无效")
	}
	result, err := operation(ctx, db, actor, input)
	switch {
	case err == nil:
		res.Data = result
		res.SetSuccess("操作成功")
		return res, nil
	case errors.Is(err, bulkmail.ErrABConfig):
		return fail(1007, "本次 A/B 测试白名单或正式退订尚未启用")
	case errors.Is(err, bulkmail.ErrABVariant):
		return fail(1003, "本次测试仅授权 A 版，不能发送 B 版")
	case errors.Is(err, bulkmail.ErrABUnsettled):
		return fail(1006, "仍有投递正在提交或结果未知，请先核对回执再结束测试")
	case errors.Is(err, bulkmail.ErrABHeld):
		return fail(1006, "发送顺序条件尚未满足，请刷新回执")
	case errors.Is(err, bulkmail.ErrABProof):
		return fail(1003, "请核对首封回执、SPF、DKIM、DMARC 均通过，且 DKIM 覆盖两个退订邮件头")
	case errors.Is(err, bulkmail.ErrABRun):
		return fail(1003, "找不到可操作的 A/B 测试")
	case errors.Is(err, bulkmail.ErrABInput), errors.Is(err, bulkmail.ErrCampaignTemplate):
		return fail(1003, "请核对五址白名单、许可记录和已批准的两版模板")
	case errors.Is(err, bulkmail.ErrCampaignChanged), errors.Is(err, bulkmail.ErrAlreadyQueued):
		return fail(1006, "确认内容已变化或已入队，请刷新回执")
	case errors.Is(err, bulkmail.ErrCampaignPolicy):
		return fail(1007, "请核对既有发件身份、回复地址、页脚地址和退订设置")
	case errors.Is(err, bulkmail.ErrCampaignBudget):
		return fail(1008, "邮件服务额度不足，请核对已排队任务和当日用量")
	default:
		return fail(1005, "暂时无法核对 A/B 状态，请先刷新回执")
	}
}

func abSameOriginJSON(request *ghttp.Request) bool {
	origin, err := sso.PublicURL()
	if err != nil || request.Method != http.MethodPost || request.Header.Get("X-Okwhip-Login") != "1" ||
		request.Header.Get("Origin") != origin {
		return false
	}
	if site := request.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		return false
	}
	contentType, _, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
	return err == nil && contentType == "application/json"
}
