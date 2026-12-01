// Okwhip modification, 2026-12-01: WhatsApp Business Cloud API admin endpoints.
// Every call needs a live administrator. Writes need a same-origin JSON POST;
// saving settings also re-checks the current password.
package okwhip_whatsapp_cloud

import (
	v1 "billionmail-core/api/okwhip_whatsapp_cloud/v1"
	"billionmail-core/internal/consts"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sso"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"billionmail-core/internal/service/okwhip/whatsappcloud"
	"billionmail-core/internal/service/public"
	service "billionmail-core/internal/service/rbac"
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

type ControllerV1 struct{}

func NewV1() *ControllerV1 { return &ControllerV1{} }

func noStore(r *ghttp.Request) {
	r.Response.Header().Set("Cache-Control", "no-store")
	r.Response.Header().Set("Referrer-Policy", "no-referrer")
}

func liveAdmin(ctx context.Context) (int64, bool) {
	accountID := g.RequestFromCtx(ctx).GetCtxVar("accountId").Int64()
	if accountID <= 0 {
		return 0, false
	}
	roles, err := authz.ActiveRoles(ctx, g.DB(), accountID)
	return accountID, err == nil && authz.HasRole(roles, "admin")
}

// jsonPost: same-origin JSON with the custom header a cross-site form cannot send.
func jsonPost(r *ghttp.Request) bool {
	public, err := sso.PublicURL()
	if err != nil {
		return false
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		return false
	}
	origin := r.Header.Get("Origin")
	media := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]))
	return r.Method == http.MethodPost && media == "application/json" && r.Header.Get("X-Okwhip-Login") == "1" && (origin == "" || origin == public)
}

func writeLog(ctx context.Context, accountID int64, message string) {
	_ = public.WriteLog(ctx, public.LogParams{Type: consts.LOGTYPE.Login, Log: message + " (account " + g.NewVar(accountID).String() + ")"})
}

var errAdmin = errors.New("仅管理员可以使用 WhatsApp 官方接口")

func (c *ControllerV1) Settings(ctx context.Context, req *v1.SettingsReq) (*v1.SettingsRes, error) {
	noStore(g.RequestFromCtx(ctx))
	res := &v1.SettingsRes{}
	if _, ok := liveAdmin(ctx); !ok {
		res.SetError(errAdmin)
		return res, nil
	}
	view, err := whatsappcloud.GetSettings()
	if err != nil {
		res.SetError(errors.New("读取 WhatsApp 官方接口配置失败"))
		return res, nil
	}
	res.Success, res.Data = true, view
	return res, nil
}

func (c *ControllerV1) SettingsSave(ctx context.Context, req *v1.SettingsSaveReq) (*v1.SettingsRes, error) {
	r := g.RequestFromCtx(ctx)
	noStore(r)
	res := &v1.SettingsRes{}
	accountID, ok := liveAdmin(ctx)
	if !ok || !jsonPost(r) {
		res.SetError(errAdmin)
		return res, nil
	}
	if err := sso.Reauthenticate(ctx, accountID, func() error { return service.VerifyAccountPassword(ctx, accountID, req.Password) }); err != nil {
		res.SetError(err)
		return res, nil
	}
	view, err := whatsappcloud.SaveSettings(whatsappcloud.SettingsInput{Enabled: req.Enabled, SendEnabled: req.SendEnabled, PhoneNumberID: req.PhoneNumberID,
		WABAID: req.WABAID, AccessToken: req.AccessToken, AppSecret: req.AppSecret, ClearAccessToken: req.ClearAccessToken, RegenerateVerifyToken: req.RegenerateVerifyToken})
	if err != nil {
		if errors.Is(err, whatsappcloud.ErrStorage) {
			err = errors.New("WhatsApp 官方接口配置保存失败：私密存储不可用")
		}
		res.SetError(err)
		return res, nil
	}
	writeLog(ctx, accountID, "changed WhatsApp Cloud API settings")
	res.Success, res.Msg, res.Data = true, "WhatsApp 官方接口配置已保存", view
	return res, nil
}

func (c *ControllerV1) Inbox(ctx context.Context, req *v1.InboxReq) (*v1.InboxRes, error) {
	noStore(g.RequestFromCtx(ctx))
	res := &v1.InboxRes{}
	if _, ok := liveAdmin(ctx); !ok {
		res.SetError(errAdmin)
		return res, nil
	}
	page, err := whatsappcloud.Inbox(ctx, g.DB(), req.Limit, req.Offset)
	if err != nil {
		res.SetError(publicError(err))
		return res, nil
	}
	res.Success, res.Data = true, page
	return res, nil
}

func (c *ControllerV1) Sent(ctx context.Context, req *v1.SentReq) (*v1.SentRes, error) {
	noStore(g.RequestFromCtx(ctx))
	res := &v1.SentRes{}
	if _, ok := liveAdmin(ctx); !ok {
		res.SetError(errAdmin)
		return res, nil
	}
	list, err := whatsappcloud.Sent(ctx, g.DB(), req.IdentityID, 50)
	if err != nil {
		res.SetError(publicError(err))
		return res, nil
	}
	res.Success, res.Data = true, list
	return res, nil
}

func (c *ControllerV1) Send(ctx context.Context, req *v1.SendReq) (*v1.SendRes, error) {
	r := g.RequestFromCtx(ctx)
	noStore(r)
	res := &v1.SendRes{}
	accountID, ok := liveAdmin(ctx)
	if !ok || !jsonPost(r) {
		res.SetError(errAdmin)
		return res, nil
	}
	actor := sourcing.Actor{ID: accountID, Label: "ui:" + g.NewVar(accountID).String(), Source: "ui", Owner: true, IdempotencyKey: req.IdempotencyKey}
	record, err := whatsappcloud.Send(ctx, g.DB(), whatsapp.NewStore(g.DB()), whatsappcloud.SendInput{IdentityID: req.IdentityID, DraftID: req.DraftID, Confirm: req.Confirm}, actor)
	res.Data = record
	if err != nil {
		res.SetError(publicError(err))
		return res, nil
	}
	writeLog(ctx, accountID, "sent one WhatsApp message through the official API")
	res.Success, res.Msg = true, "已提交给 WhatsApp 官方接口"
	return res, nil
}

func publicError(err error) error {
	switch {
	case errors.Is(err, whatsappcloud.ErrDisabled), errors.Is(err, whatsapp.ErrDisabled):
		return errors.New("WhatsApp 官方接口尚未配置，或真实发送开关未打开")
	case errors.Is(err, whatsappcloud.ErrWindowClosed), errors.Is(err, whatsappcloud.ErrConfirm), errors.Is(err, whatsappcloud.ErrConflict), errors.Is(err, whatsappcloud.ErrSendFailed), errors.Is(err, whatsappcloud.ErrSendUncertain):
		return err
	case errors.Is(err, whatsapp.ErrBlocked):
		return errors.New("该联系人已拒绝联系、被拉黑，或所属公司已排除/禁发，不能发送")
	case errors.Is(err, whatsapp.ErrForbidden):
		return errors.New("该联系人没有记录可用的 WhatsApp 号码")
	case errors.Is(err, whatsapp.ErrNotFound):
		return errors.New("找不到该联系人或草稿")
	case errors.Is(err, whatsapp.ErrInvalid), errors.Is(err, whatsappcloud.ErrPayload):
		return errors.New("请求参数无效，只能发送已保存的文字草稿")
	}
	return errors.New("WhatsApp 官方接口暂时不可用，请稍后重试")
}
