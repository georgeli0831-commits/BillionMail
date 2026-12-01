// Okwhip modification, 2026-11-30: Google / Cloudflare Access entry points.
// Every success issues exactly the original password-login session.
package okwhip_auth

import (
	v1 "billionmail-core/api/okwhip_auth/v1"
	"billionmail-core/internal/consts"
	rbacController "billionmail-core/internal/controller/rbac"
	"billionmail-core/internal/model"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sso"
	"billionmail-core/internal/service/okwhip/workspace"
	"billionmail-core/internal/service/public"
	service "billionmail-core/internal/service/rbac"
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

const cookieName = "okwhip_sso"

type ControllerV1 struct{}

func NewV1() *ControllerV1 { return &ControllerV1{} }

func (c *ControllerV1) Methods(ctx context.Context, req *v1.MethodsReq) (*v1.MethodsRes, error) {
	noStore(g.RequestFromCtx(ctx))
	res := &v1.MethodsRes{}
	res.Success, res.Data = true, sso.Available()
	return res, nil
}

// sameOrigin rejects browser requests from any other origin. The API group's
// CORS middleware reflects origins, so session-issuing endpoints check here.
func sameOrigin(r *ghttp.Request) bool {
	public, err := sso.PublicURL()
	if err != nil {
		return false
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		return false
	}
	origin := r.Header.Get("Origin")
	return origin == "" || origin == public
}

// jsonPost requires a same-origin JSON POST with a custom header, which a
// cross-site form cannot send without a CORS preflight.
func jsonPost(r *ghttp.Request) bool {
	media := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]))
	return r.Method == http.MethodPost && media == "application/json" && r.Header.Get("X-Okwhip-Login") == "1" && sameOrigin(r)
}

func noStore(r *ghttp.Request) {
	r.Response.Header().Set("Cache-Control", "no-store")
	r.Response.Header().Set("Pragma", "no-cache")
	r.Response.Header().Set("Referrer-Policy", "no-referrer")
}

func setBrowserCookie(r *ghttp.Request, value string, maxAge int) {
	public, _ := sso.PublicURL()
	cookie := &http.Cookie{Name: cookieName, Value: value, Path: "/api/okwhip/auth", MaxAge: maxAge, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(public, "https://")}
	r.Response.Header().Add("Set-Cookie", cookie.String())
}

func browserCookie(r *ghttp.Request) string {
	cookie, err := r.Request.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return cookie.Value
}

// reauthenticate requires the signed-in account's current password for any
// change to persistent sign-in data: a bearer JWT alone is not enough. One
// attempt is reserved atomically before bcrypt (5 per account per 5 minutes).
func reauthenticate(ctx context.Context, accountID int64, password string) error {
	return sso.Reauthenticate(ctx, accountID, func() error { return service.VerifyAccountPassword(ctx, accountID, password) })
}

// liveAdmin re-reads account status and roles from the database instead of
// trusting JWT claims or the 20-second legacy role cache.
func liveAdmin(ctx context.Context, accountID int64) bool {
	if accountID <= 0 {
		return false
	}
	roles, err := authz.ActiveRoles(ctx, g.DB(), accountID)
	return err == nil && authz.HasRole(roles, "admin")
}

func currentAdmin(ctx context.Context) (int64, bool) {
	accountID := g.RequestFromCtx(ctx).GetCtxVar("accountId").Int64()
	return accountID, liveAdmin(ctx, accountID)
}

func (c *ControllerV1) start(ctx context.Context, intent string, accountID int64, password string) (*v1.GoogleStartRes, error) {
	r := g.RequestFromCtx(ctx)
	noStore(r)
	res := &v1.GoogleStartRes{}
	if !jsonPost(r) {
		res.SetError(sso.ErrInvalid)
		return res, nil
	}
	if intent == sso.IntentBind {
		if err := reauthenticate(ctx, accountID, password); err != nil {
			res.SetError(err)
			return res, nil
		}
	}
	start, err := sso.StartGoogle(ctx, intent, accountID)
	if err != nil {
		res.SetError(publicError(err))
		return res, nil
	}
	setBrowserCookie(r, start.BrowserBinding, 600)
	res.Success, res.Data.URL = true, start.AuthURL
	return res, nil
}

func (c *ControllerV1) GoogleStart(ctx context.Context, req *v1.GoogleStartReq) (*v1.GoogleStartRes, error) {
	return c.start(ctx, sso.IntentLogin, 0, "")
}

func (c *ControllerV1) GoogleBindStart(ctx context.Context, req *v1.GoogleBindStartReq) (*v1.GoogleStartRes, error) {
	accountID, ok := currentAdmin(ctx)
	if !ok {
		res := &v1.GoogleStartRes{}
		res.SetError(errors.New("仅管理员可以绑定登录方式"))
		return res, nil
	}
	return c.start(ctx, sso.IntentBind, accountID, req.Password)
}

func redirect(r *ghttp.Request, path string, params url.Values) {
	public, err := sso.PublicURL()
	if err != nil {
		public = ""
	}
	target := public + path
	if len(params) > 0 {
		target += "?" + params.Encode()
	}
	noStore(r)
	r.Response.Header().Set("Location", target)
	r.Response.WriteHeader(http.StatusFound)
	r.Response.Write("Redirecting")
}

// GoogleCallback is a top-level navigation from Google. It never returns a
// session token in the URL: login yields a 60-second single-use ticket bound
// to the same browser cookie.
func (c *ControllerV1) GoogleCallback(ctx context.Context, req *v1.GoogleCallbackReq) (*v1.RedirectRes, error) {
	r := g.RequestFromCtx(ctx)
	query := r.URL.Query()
	browser := browserCookie(r)
	result, err := sso.FinishGoogle(ctx, g.DB(), query.Get("state"), query.Get("code"), browser)
	if err != nil || query.Get("error") != "" {
		setBrowserCookie(r, "", -1)
		redirect(r, "/login", url.Values{"sso_error": {errorCode(err)}})
		return &v1.RedirectRes{}, nil
	}
	if result.Intent == sso.IntentBind {
		// The browser cookie stays until the page commits with its session.
		redirect(r, "/settings/account-security", url.Values{"bind_ticket": {result.Ticket}})
		return &v1.RedirectRes{}, nil
	}
	// The browser cookie stays until the ticket is exchanged.
	redirect(r, "/login", url.Values{"sso": {result.Ticket}})
	return &v1.RedirectRes{}, nil
}

func (c *ControllerV1) Exchange(ctx context.Context, req *v1.ExchangeReq) (*v1.LoginRes, error) {
	r := g.RequestFromCtx(ctx)
	noStore(r)
	res := &v1.LoginRes{}
	if !jsonPost(r) {
		res.SetError(sso.ErrInvalid)
		return res, nil
	}
	accountID, provider, err := sso.RedeemTicket(ctx, req.Ticket, browserCookie(r))
	setBrowserCookie(r, "", -1)
	if err != nil {
		res.SetError(sso.ErrInvalid)
		return res, nil
	}
	return issue(ctx, res, accountID, provider)
}

// CFLogin is reached only through the Access-protected path. Without an
// Access session the edge sends the browser to the identity provider first,
// so no XHR or CORS is involved. Success redirects with a browser-bound ticket.
func (c *ControllerV1) CFLogin(ctx context.Context, req *v1.CFLoginReq) (*v1.RedirectRes, error) {
	r := g.RequestFromCtx(ctx)
	ticket, browser, err := sso.AccessLoginTicket(ctx, g.DB(), r.Header.Get(sso.AccessHeader))
	if err != nil {
		redirect(r, "/login", url.Values{"sso_error": {errorCode(err)}})
		return &v1.RedirectRes{}, nil
	}
	setBrowserCookie(r, browser, 120)
	redirect(r, "/login", url.Values{"sso": {ticket}})
	return &v1.RedirectRes{}, nil
}

func (c *ControllerV1) AccessBindPrepare(ctx context.Context, req *v1.AccessBindPrepareReq) (*v1.GoogleStartRes, error) {
	r := g.RequestFromCtx(ctx)
	noStore(r)
	res := &v1.GoogleStartRes{}
	accountID, ok := currentAdmin(ctx)
	if !ok || !jsonPost(r) {
		res.SetError(errors.New("仅管理员可以绑定登录方式"))
		return res, nil
	}
	if err := reauthenticate(ctx, accountID, req.Password); err != nil {
		res.SetError(err)
		return res, nil
	}
	nonce, browser, err := sso.PrepareAccessBind(ctx, accountID)
	if err != nil {
		res.SetError(publicError(err))
		return res, nil
	}
	setBrowserCookie(r, browser, 600)
	res.Success, res.Data.URL = true, "/api/okwhip/auth/cf/bind?"+url.Values{"b": {nonce}}.Encode()
	return res, nil
}

func (c *ControllerV1) CFBind(ctx context.Context, req *v1.CFBindReq) (*v1.RedirectRes, error) {
	r := g.RequestFromCtx(ctx)
	ticket, err := sso.FinishAccessBind(ctx, r.URL.Query().Get("b"), browserCookie(r), r.Header.Get(sso.AccessHeader))
	if err != nil {
		setBrowserCookie(r, "", -1)
		redirect(r, "/settings/account-security", url.Values{"bind_error": {errorCode(err)}})
		return &v1.RedirectRes{}, nil
	}
	redirect(r, "/settings/account-security", url.Values{"bind_ticket": {ticket}})
	return &v1.RedirectRes{}, nil
}

// BindCommit is called by the settings page with the current JWT. The ticket
// must belong to this account and browser, and the account must still be an
// active administrator at this moment.
func (c *ControllerV1) BindCommit(ctx context.Context, req *v1.BindCommitReq) (*v1.StandardRes, error) {
	r := g.RequestFromCtx(ctx)
	noStore(r)
	res := &v1.StandardRes{}
	if !jsonPost(r) {
		res.SetError(sso.ErrInvalid)
		return res, nil
	}
	accountID := r.GetCtxVar("accountId").Int64()
	provider, err := sso.CommitBind(ctx, g.DB(), req.Ticket, browserCookie(r), accountID, func(id int64) bool { return liveAdmin(ctx, id) })
	setBrowserCookie(r, "", -1)
	if err != nil {
		res.SetError(publicError(err))
		return res, nil
	}
	writeLog(ctx, accountID, "bound "+provider+" sign-in")
	res.Success, res.Msg = true, "已绑定"
	return res, nil
}

// LoginEmail sets the current account's own login email after re-checking
// its password. Username login is unchanged; no third-party binding happens.
func (c *ControllerV1) LoginEmail(ctx context.Context, req *v1.LoginEmailReq) (*v1.LoginEmailRes, error) {
	r := g.RequestFromCtx(ctx)
	noStore(r)
	res := &v1.LoginEmailRes{}
	accountID := r.GetCtxVar("accountId").Int64()
	if accountID <= 0 || !jsonPost(r) {
		res.SetError(sso.ErrInvalid)
		return res, nil
	}
	if service.NormalizeLoginEmail(req.Email) == "" {
		res.SetError(service.ErrLoginEmail)
		return res, nil
	}
	if err := reauthenticate(ctx, accountID, req.Password); err != nil {
		res.SetError(err)
		return res, nil
	}
	email, err := service.SetLoginEmail(ctx, accountID, req.Email)
	if err != nil {
		if errors.Is(err, service.ErrLoginEmail) {
			res.SetError(err)
		} else {
			res.SetError(errors.New("保存登录邮箱失败"))
		}
		return res, nil
	}
	writeLog(ctx, accountID, "changed login email")
	res.Success, res.Msg, res.Data.Email = true, "登录邮箱已保存", email
	return res, nil
}

func (c *ControllerV1) Identities(ctx context.Context, req *v1.IdentitiesReq) (*v1.IdentitiesRes, error) {
	res := &v1.IdentitiesRes{}
	r := g.RequestFromCtx(ctx)
	noStore(r)
	accountID := r.GetCtxVar("accountId").Int64()
	identities, err := sso.List(ctx, g.DB(), accountID)
	email, emailErr := g.DB().GetValue(ctx, "SELECT email FROM account WHERE account_id=?", accountID)
	if err != nil || emailErr != nil || accountID <= 0 {
		res.SetError(errors.New("读取登录方式失败"))
		return res, nil
	}
	res.Success, res.Data.Methods, res.Data.Identities, res.Data.Email = true, sso.Available(), identities, email.String()
	return res, nil
}

func (c *ControllerV1) Unbind(ctx context.Context, req *v1.UnbindReq) (*v1.StandardRes, error) {
	res := &v1.StandardRes{}
	noStore(g.RequestFromCtx(ctx))
	accountID, ok := currentAdmin(ctx)
	if !ok {
		res.SetError(errors.New("仅管理员可以解绑登录方式"))
		return res, nil
	}
	if !jsonPost(g.RequestFromCtx(ctx)) {
		res.SetError(sso.ErrInvalid)
		return res, nil
	}
	if err := reauthenticate(ctx, accountID, req.Password); err != nil {
		res.SetError(err)
		return res, nil
	}
	if err := sso.Unbind(ctx, g.DB(), accountID, req.Provider); err != nil {
		res.SetError(errors.New("解绑失败"))
		return res, nil
	}
	writeLog(ctx, accountID, "removed "+req.Provider+" sign-in")
	res.Success, res.Msg = true, "已解绑"
	return res, nil
}

// Settings is readable only by a live administrator and never returns the
// Google client secret.
func (c *ControllerV1) Settings(ctx context.Context, req *v1.SettingsReq) (*v1.SettingsRes, error) {
	r := g.RequestFromCtx(ctx)
	noStore(r)
	res := &v1.SettingsRes{}
	if _, ok := currentAdmin(ctx); !ok {
		res.SetError(errors.New("仅管理员可以查看登录方式配置"))
		return res, nil
	}
	view, err := sso.GetSettings()
	if err != nil {
		res.SetError(errors.New("读取登录方式配置失败"))
		return res, nil
	}
	res.Success, res.Data = true, view
	return res, nil
}

// SettingsSave requires a same-origin JSON POST, a live administrator and the
// current password. It stores configuration only: no provider is contacted.
func (c *ControllerV1) SettingsSave(ctx context.Context, req *v1.SettingsSaveReq) (*v1.SettingsRes, error) {
	r := g.RequestFromCtx(ctx)
	noStore(r)
	res := &v1.SettingsRes{}
	accountID, ok := currentAdmin(ctx)
	if !ok || !jsonPost(r) {
		res.SetError(errors.New("仅管理员可以修改登录方式配置"))
		return res, nil
	}
	if err := reauthenticate(ctx, accountID, req.Password); err != nil {
		res.SetError(err)
		return res, nil
	}
	view, err := sso.SaveSettings(sso.SettingsInput{
		GoogleEnabled: req.GoogleEnabled, GoogleClientID: req.GoogleClientID, GoogleSecret: req.GoogleSecret,
		ClearGoogleSecret: req.ClearGoogleSecret, AccessEnabled: req.AccessEnabled,
		AccessTeamDomain: req.AccessTeamDomain, AccessAUD: req.AccessAUD, AllowedEmails: req.AllowedEmails,
	})
	if err != nil {
		if errors.Is(err, sso.ErrSettingsStorage) {
			res.SetError(errors.New("登录方式配置保存失败：私密存储不可用"))
		} else {
			res.SetError(err)
		}
		return res, nil
	}
	writeLog(ctx, accountID, "changed optional sign-in settings")
	res.Success, res.Msg, res.Data = true, "登录方式配置已保存", view
	return res, nil
}

func issue(ctx context.Context, res *v1.LoginRes, accountID int64, provider string) (*v1.LoginRes, error) {
	var account model.Account
	if err := g.DB().Model("account").Ctx(ctx).Where("account_id", accountID).Scan(&account); err != nil || account.AccountId == 0 {
		res.SetError(sso.ErrNotBound)
		return res, nil
	}
	session, err := service.IssueSession(ctx, &account, true)
	if err != nil {
		res.SetError(errors.New("账号不可用"))
		return res, nil
	}
	// Every sign-in method ends in the same shared workspace session as the
	// password login, or in nothing: a failed start revokes the new pair.
	if workspace.Enabled() {
		if err := workspace.Begin(g.RequestFromCtx(ctx), session); err != nil {
			workspace.Abandon(session)
			res.SetError(errors.New("登录会话建立失败，请重试"))
			return res, nil
		}
	}
	rbacController.FillLoginRes(res, session)
	_ = public.WriteLog(ctx, public.LogParams{Type: consts.LOGTYPE.Login, Log: "The user:" + account.Username + " login was successful via " + provider})
	return res, nil
}

func writeLog(ctx context.Context, accountID int64, message string) {
	_ = public.WriteLog(ctx, public.LogParams{Type: consts.LOGTYPE.Login, Log: message + " (account " + g.NewVar(accountID).String() + ")"})
}

func publicError(err error) error {
	switch {
	case errors.Is(err, sso.ErrDisabled), errors.Is(err, sso.ErrNotBound), errors.Is(err, sso.ErrAlreadyBound),
		errors.Is(err, sso.ErrBindSession), errors.Is(err, sso.ErrTooManyAttempts), errors.Is(err, sso.ErrNotAllowed):
		return err
	}
	return sso.ErrInvalid
}

func errorCode(err error) string {
	switch {
	case errors.Is(err, sso.ErrDisabled):
		return "disabled"
	case errors.Is(err, sso.ErrNotBound):
		return "not_bound"
	case errors.Is(err, sso.ErrAlreadyBound):
		return "already_bound"
	case errors.Is(err, sso.ErrNotAllowed):
		return "not_allowed"
	}
	return "invalid"
}
