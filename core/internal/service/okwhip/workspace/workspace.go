// Package workspace shares one password sign-in between this console and the
// N2O admin (okwhip modification, 2026-12-01).
//
// The console keeps its own host-only session cookie. A successful password
// login regenerates that session with a strong random id, stores the issued
// access and refresh tokens in it, and also sets the same id as a
// parent-domain HttpOnly cookie. The N2O admin server never sees a token: it
// forwards the id to Inspect, which answers only with the account. No new
// shared secret exists.
package workspace

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"billionmail-core/internal/consts"
	"billionmail-core/internal/model"
	"billionmail-core/internal/service/okwhip/sso"
	service "billionmail-core/internal/service/rbac"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

const (
	CookieName  = "okwhip_workspace_sid"
	SessionName = "billion_mail"
	InspectPath = "/api/okwhip/auth/workspace/inspect"
	RestorePath = "/api/okwhip/auth/workspace/restore"
	LogoutPath  = "/api/okwhip/auth/workspace/logout"

	keyAccount = "okwhip_workspace_account"
	keyAccess  = "SignedToken"
	keyRefresh = "RefreshToken"
)

var (
	ErrNoSession   = errors.New("no workspace session")
	ErrUnavailable = errors.New("workspace session storage unavailable")
	sidPattern     = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Enabled is the production single password sign-in mode.
func Enabled() bool { return sso.PasswordOnly() }

// EffectiveSafePath is the console safe path in force. In the production
// single password sign-in the bare console and /login open directly; API
// auth, RBAC, rate limits and the captcha are unchanged, and the configured
// value itself is left as is.
func EffectiveSafePath(configured string) string {
	if Enabled() {
		return ""
	}
	return strings.TrimPrefix(configured, "/")
}

func newID(time.Duration) string {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		panic(err)
	}
	return hex.EncodeToString(raw)
}

// cookieDomain is the parent of the console host: console.example.com gives
// example.com. A local http console gets a host-only cookie.
func cookieDomain() (domain string, secure bool) {
	public, err := sso.PublicURL()
	if err != nil {
		return "", false
	}
	u, _ := url.Parse(public)
	labels := strings.Split(u.Hostname(), ".")
	if u.Scheme != "https" || len(labels) < 3 {
		return "", u.Scheme == "https"
	}
	return strings.Join(labels[1:], "."), true
}

func setCookie(r *ghttp.Request, value string, maxAge int) {
	domain, secure := cookieDomain()
	cookie := &http.Cookie{Name: CookieName, Value: value, Domain: domain, Path: "/", MaxAge: maxAge, HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode}
	r.Response.Header().Add("Set-Cookie", cookie.String())
}

func clearCookie(r *ghttp.Request) { setCookie(r, "", -1) }

func cookieAge() int { return int(service.JWT().RefreshExpiry.Seconds()) }

// Begin runs after a successful password login: it replaces the session id
// (fixation), stores both tokens and sets the parent-domain cookie.
func Begin(r *ghttp.Request, session service.Session) error {
	if err := r.Session.SetIdFunc(newID); err != nil {
		return err
	}
	id, err := r.Session.RegenerateId(true)
	if err != nil {
		return err
	}
	if err := r.Session.SetMap(map[string]interface{}{keyAccount: session.Account.AccountId, keyAccess: session.Token, keyRefresh: session.RefreshToken}); err != nil {
		return err
	}
	r.Cookie.SetSessionId(id)
	setCookie(r, id, cookieAge())
	return nil
}

// Update keeps the stored tokens current after a token refresh of the same
// workspace account; other sessions are untouched.
func Update(r *ghttp.Request, accountID int64, access, refresh string) {
	if !Enabled() || r.Session.MustGet(keyAccount, 0).Int64() != accountID || accountID <= 0 {
		return
	}
	_ = r.Session.SetMap(map[string]interface{}{keyAccess: access, keyRefresh: refresh})
}

// singleSession requires exactly one console session cookie with the strong
// id format, and no header fallback.
func singleSession(r *ghttp.Request) bool {
	if r.Header.Get(SessionName) != "" {
		return false
	}
	var values []string
	for _, cookie := range r.Request.Cookies() {
		if cookie.Name == SessionName {
			values = append(values, cookie.Value)
		}
	}
	return len(values) == 1 && sidPattern.MatchString(values[0])
}

func blacklisted(ctx context.Context, id string) (bool, error) {
	n, err := g.Redis().Exists(ctx, consts.JWT_BLACK_LIST_KEY_PREFIX+id)
	return n > 0, err
}

// liveAdmin distinguishes storage failure from an inactive or non-admin account.
func liveAdmin(ctx context.Context, accountID int64) (*model.Account, error) {
	var account model.Account
	if err := g.DB().Model("account").Ctx(ctx).Where("account_id", accountID).Scan(&account); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUnavailable
	}
	if account.AccountId != accountID || account.Status != 1 {
		return nil, ErrNoSession
	}
	n, err := g.DB().GetCount(ctx, `SELECT COUNT(*) FROM account_role ar JOIN role r ON r.role_id=ar.role_id WHERE ar.account_id=? AND r.status=1 AND r.role_name='admin'`, accountID)
	if err != nil {
		return nil, ErrUnavailable
	}
	if n == 0 {
		return nil, ErrNoSession
	}
	return &account, nil
}

// Identity is all Inspect discloses.
type Identity struct {
	AccountID int64  `json:"account_id"`
	Username  string `json:"username"`
	ExpiresAt int64  `json:"expires_at"`
}

func stored(r *ghttp.Request) (int64, string, string, error) {
	data, err := r.Session.Data()
	if err != nil {
		return 0, "", "", ErrUnavailable
	}
	account := g.NewVar(data[keyAccount]).Int64()
	if account <= 0 {
		return 0, "", "", ErrNoSession
	}
	return account, g.NewVar(data[keyAccess]).String(), g.NewVar(data[keyRefresh]).String(), nil
}

// Inspect verifies the session's access token (never an API or refresh
// token), its revocation and expiry, and that the account is a live admin.
func Inspect(r *ghttp.Request) (Identity, error) {
	if !singleSession(r) {
		return Identity{}, ErrNoSession
	}
	ctx := r.Context()
	account, access, _, err := stored(r)
	if err != nil {
		return Identity{}, err
	}
	claims, err := service.JWT().ParseToken(access)
	if err != nil || claims.Subject != "access_token" || claims.ApiToken || claims.AccountId != account || claims.ExpiresAt == nil || claims.ID == "" {
		return Identity{}, ErrNoSession
	}
	if revoked, err := blacklisted(ctx, claims.ID); err != nil {
		return Identity{}, ErrUnavailable
	} else if revoked {
		return Identity{}, ErrNoSession
	}
	row, err := liveAdmin(ctx, account)
	if err != nil {
		return Identity{}, err
	}
	return Identity{AccountID: row.AccountId, Username: row.Username, ExpiresAt: claims.ExpiresAt.Unix()}, nil
}

// Restore re-issues the original login session from the stored refresh token
// for the console front end, rotating both stored tokens.
func Restore(r *ghttp.Request) (service.Session, error) {
	if !singleSession(r) {
		return service.Session{}, ErrNoSession
	}
	ctx := r.Context()
	account, access, refresh, err := stored(r)
	if err != nil {
		return service.Session{}, err
	}
	claims, err := service.JWT().ParseRefreshToken(refresh)
	if err != nil || claims.AccountId != account || claims.ApiToken || claims.ID == "" {
		return service.Session{}, ErrNoSession
	}
	if revoked, err := blacklisted(ctx, claims.ID); err != nil {
		return service.Session{}, ErrUnavailable
	} else if revoked {
		return service.Session{}, ErrNoSession
	}
	row, err := liveAdmin(ctx, account)
	if err != nil {
		return service.Session{}, err
	}
	session, err := service.IssueSession(ctx, row, true)
	if err != nil {
		return service.Session{}, ErrUnavailable
	}
	if err := service.JWT().InvalidateToken(claims); err != nil {
		return service.Session{}, ErrUnavailable
	}
	if err := revoke(access); err != nil {
		return service.Session{}, err
	}
	if err := r.Session.SetMap(map[string]interface{}{keyAccess: session.Token, keyRefresh: session.RefreshToken}); err != nil {
		return service.Session{}, ErrUnavailable
	}
	setCookie(r, r.Session.MustId(), cookieAge())
	return session, nil
}

// revoke blacklists a still-valid access or refresh token. An unparseable or
// already expired token needs nothing; a revocation write failure is reported.
func revoke(token string) error {
	if token == "" {
		return nil
	}
	claims, err := service.JWT().ParseToken(token)
	if err != nil || claims.ApiToken {
		return nil
	}
	if err := service.JWT().InvalidateToken(claims); err != nil {
		return ErrUnavailable
	}
	return nil
}

// End revokes the stored access and refresh tokens, empties the session and
// clears the parent-domain cookie. It is used by both logout paths and fails
// closed: on any storage or revocation error nothing claims success and the
// session is kept so a retry can finish it.
func End(r *ghttp.Request) error {
	data, err := r.Session.Data()
	if err != nil {
		return ErrUnavailable
	}
	if err := revoke(g.NewVar(data[keyAccess]).String()); err != nil {
		return err
	}
	if err := revoke(g.NewVar(data[keyRefresh]).String()); err != nil {
		return err
	}
	if err := r.Session.RemoveAll(); err != nil {
		return ErrUnavailable
	}
	if Enabled() {
		clearCookie(r)
	}
	return nil
}
