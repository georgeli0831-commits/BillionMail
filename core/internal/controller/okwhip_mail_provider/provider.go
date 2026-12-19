// Okwhip modification, 2026-12-01: HTTPS email provider admin endpoints. Every
// call needs a live administrator; saving needs a same-origin JSON POST and the
// current password. No endpoint sends mail.
package okwhip_mail_provider

import (
	v1 "billionmail-core/api/okwhip_mail_provider/v1"
	"billionmail-core/internal/consts"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/internal/service/okwhip/sso"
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

var errAdmin = errors.New("仅管理员可以配置 HTTPS 邮件服务")
var saveProviderSettings = mailprovider.SaveSettings

func (c *ControllerV1) Settings(ctx context.Context, req *v1.SettingsReq) (*v1.SettingsRes, error) {
	noStore(g.RequestFromCtx(ctx))
	res := &v1.SettingsRes{}
	if _, ok := liveAdmin(ctx); !ok {
		res.SetError(errAdmin)
		return res, nil
	}
	view, err := mailprovider.GetSettings()
	if err != nil {
		res.SetError(errors.New("读取 HTTPS 邮件服务配置失败"))
		return res, nil
	}
	res.Success, res.Data = true, view
	return res, nil
}

func (c *ControllerV1) SettingsSave(ctx context.Context, req *v1.SettingsSaveReq) (*v1.SettingsRes, error) {
	r := g.RequestFromCtx(ctx)
	noStore(r)
	res := &v1.SettingsRes{}
	// GF max-length measures the JSON string for slices, not item count.
	// Bound the submitted list before authentication work or private storage.
	if len(req.Domains) > 10 {
		res.SetError(errors.New("发件域名最多 10 个"))
		return res, nil
	}
	if len(req.SenderIdentities) > mailprovider.MaxSenderIdentities {
		res.SetError(errors.New("HTTPS 发件身份最多 5 个"))
		return res, nil
	}
	accountID, ok := liveAdmin(ctx)
	if !ok || !jsonPost(r) {
		res.SetError(errAdmin)
		return res, nil
	}
	if err := sso.Reauthenticate(ctx, accountID, func() error { return service.VerifyAccountPassword(ctx, accountID, req.Password) }); err != nil {
		res.SetError(err)
		return res, nil
	}
	view, err := saveProviderSettings(mailprovider.SettingsInput{
		Enabled: req.Enabled, APIKey: req.APIKey, ClearAPIKey: req.ClearAPIKey,
		Domains: req.Domains, SenderIdentities: req.SenderIdentities,
		DefaultSenderEmail: req.DefaultSenderEmail, PostalAddress: req.PostalAddress,
	})
	if err != nil {
		if errors.Is(err, mailprovider.ErrStorage) {
			err = errors.New("HTTPS 邮件服务配置保存失败：私密存储不可用")
		}
		res.SetError(err)
		return res, nil
	}
	_ = public.WriteLog(ctx, public.LogParams{Type: consts.LOGTYPE.Login, Log: "changed HTTPS email provider settings (account " + g.NewVar(accountID).String() + ")"})
	res.Success, res.Msg, res.Data = true, "HTTPS 邮件服务配置已保存", view
	return res, nil
}
