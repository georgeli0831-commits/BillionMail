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
	"os"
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

// Enabled is the production shared workspace session (2026-12-01): one
// console entrance whose session is shared with the N2O admin. It is tied to
// the production profile only; which sign-in methods exist is decided by the
// sso package (password always, Google/Access once configured), and every
// method ends in Begin.
func Enabled() bool { return os.Getenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE") == "production-v1" }

// Abandon revokes a freshly issued pair whose workspace session could not be
// started, so a failed sign-in never leaves usable tokens behind.
func Abandon(session service.Session) {
	_ = revoke(session.Token)
	_ = revoke(session.RefreshToken)
}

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

// Session state that must hold across concurrent requests lives in Redis,
// because the GF file storage persists a request's session copy only when
// that request finishes:
//   - a refresh token is consumed atomically (SET NX on its revocation key),
//     so of two concurrent restores exactly one is issued new tokens;
//   - every token issued for a session id is recorded, and logout marks the
//     id ended before it revokes the recorded tokens. A restore records its
//     new tokens and then re-checks the mark, so either it sees the mark and
//     revokes its own tokens, or logout sees and revokes them.
const (
	endedPrefix   = "OKWHIP_WORKSPACE_ENDED:"
	issuedPrefix  = "OKWHIP_WORKSPACE_ISSUED:"
	refreshPrefix = "OKWHIP_WORKSPACE_REFRESH:"
)

func stateTTL() time.Duration { return service.JWT().RefreshExpiry + time.Hour }

// record adds the token ids of a session to its issued set (id -> expiry).
// A refresh token also maps back to its session id, so the legacy refresh
// endpoint keeps a workspace chain bound to the same session.
func record(ctx context.Context, sid string, tokens ...string) error {
	key := issuedPrefix + sid
	for _, token := range tokens {
		claims, err := service.JWT().ParseToken(token)
		if err != nil || claims.ExpiresAt == nil || claims.ID == "" {
			return ErrUnavailable
		}
		if _, err := g.Redis().Do(ctx, "HSET", key, claims.ID, claims.ExpiresAt.Unix()); err != nil {
			return ErrUnavailable
		}
		if claims.Subject == "refresh_token" {
			if _, err := g.Redis().Do(ctx, "SET", refreshPrefix+claims.ID, sid, "PX", stateTTL().Milliseconds()); err != nil {
				return ErrUnavailable
			}
		}
	}
	if _, err := g.Redis().Do(ctx, "PEXPIRE", key, stateTTL().Milliseconds()); err != nil {
		return ErrUnavailable
	}
	return nil
}

// issued reports whether a token id was issued for this session id.
func issued(ctx context.Context, sid, id string) (bool, error) {
	value, err := g.Redis().Do(ctx, "HEXISTS", issuedPrefix+sid, id)
	if err != nil {
		return false, ErrUnavailable
	}
	return value.Int() == 1, nil
}

func ended(ctx context.Context, sid string) (bool, error) {
	n, err := g.Redis().Exists(ctx, endedPrefix+sid)
	if err != nil {
		return false, ErrUnavailable
	}
	return n > 0, nil
}

// blacklistID revokes one token id until its expiry.
func blacklistID(ctx context.Context, id string, expiresAt int64) error {
	ttl := expiresAt - time.Now().Unix()
	if ttl <= 0 {
		return nil
	}
	if err := g.Redis().SetEX(ctx, consts.JWT_BLACK_LIST_KEY_PREFIX+id, 0, ttl); err != nil {
		return ErrUnavailable
	}
	return nil
}

// revokeIssued revokes every token recorded for the session id.
func revokeIssued(ctx context.Context, sid string) error {
	value, err := g.Redis().Do(ctx, "HGETALL", issuedPrefix+sid)
	if err != nil {
		return ErrUnavailable
	}
	for id, exp := range value.MapStrStr() {
		if id == "" {
			return ErrUnavailable
		}
		if err := blacklistID(ctx, id, g.NewVar(exp).Int64()); err != nil {
			return err
		}
	}
	return nil
}

// consume atomically spends a refresh token: false when it was already spent
// or revoked.
func consume(ctx context.Context, claims *service.JWTCustomClaims) (bool, error) {
	ttl := time.Until(claims.ExpiresAt.Time).Milliseconds()
	if ttl <= 0 {
		return false, nil
	}
	value, err := g.Redis().Do(ctx, "SET", consts.JWT_BLACK_LIST_KEY_PREFIX+claims.ID, 0, "NX", "PX", ttl)
	if err != nil {
		return false, ErrUnavailable
	}
	return !value.IsNil() && value.String() == "OK", nil
}

// Begin runs after a successful password login: it replaces the session id
// (fixation), records and stores both tokens and sets the parent-domain cookie.
func Begin(r *ghttp.Request, session service.Session) error {
	if err := r.Session.SetIdFunc(newID); err != nil {
		return err
	}
	id, err := r.Session.RegenerateId(true)
	if err != nil {
		return err
	}
	if err := record(r.Context(), id, session.Token, session.RefreshToken); err != nil {
		return err
	}
	if err := r.Session.SetMap(map[string]interface{}{keyAccount: session.Account.AccountId, keyAccess: session.Token, keyRefresh: session.RefreshToken}); err != nil {
		return err
	}
	r.Cookie.SetSessionId(id)
	setCookie(r, id, cookieAge())
	return nil
}

// Refresh guards the original /api/refresh-token endpoint. In the production
// profile a refresh token must belong to a workspace session; it is consumed atomically and the new pair
// is recorded under the same session id and re-checked against its ended
// mark, exactly like Restore. Outside the production profile the original
// behaviour is kept. ErrUnavailable means storage failed (HTTP 503). Call Begin before issuing and Finish after.
type Refresh struct {
	sid string
}

func BeginRefresh(ctx context.Context, claims *service.JWTCustomClaims) (*Refresh, error) {
	if !Enabled() || claims == nil || claims.ID == "" || claims.ExpiresAt == nil {
		return &Refresh{}, nil
	}
	value, err := g.Redis().Do(ctx, "GET", refreshPrefix+claims.ID)
	if err != nil {
		return nil, ErrUnavailable
	}
	// In the password-only production profile every login is a workspace
	// session, so a refresh token without (or evicted from) its session
	// mapping is refused instead of falling back to the unbound legacy path.
	sid := value.String()
	if value.IsNil() || !sidPattern.MatchString(sid) {
		return nil, ErrNoSession
	}
	if done, err := ended(ctx, sid); err != nil {
		return nil, err
	} else if done {
		return nil, ErrNoSession
	}
	if spent, err := consume(ctx, claims); err != nil {
		return nil, err
	} else if !spent {
		return nil, ErrNoSession
	}
	return &Refresh{sid: sid}, nil
}

// Finish records the new pair; on any failure or a concurrent logout it
// revokes the pair and reports an error. The caller's own session copy is
// updated only when it is that workspace session.
func (f *Refresh) Finish(r *ghttp.Request, access, refresh string) error {
	if f == nil || f.sid == "" {
		return nil
	}
	ctx := r.Context()
	discard := func(cause error) error {
		_ = revoke(access)
		_ = revoke(refresh)
		return cause
	}
	if RestoreHook != nil {
		RestoreHook("refresh-issued")
	}
	if err := record(ctx, f.sid, access, refresh); err != nil {
		return discard(ErrUnavailable)
	}
	if RestoreHook != nil {
		RestoreHook("refresh-recorded")
	}
	if done, err := ended(ctx, f.sid); err != nil {
		return discard(err)
	} else if done {
		return discard(ErrNoSession)
	}
	if r.Cookie.GetSessionId() == f.sid {
		if err := r.Session.SetMap(map[string]interface{}{keyAccess: access, keyRefresh: refresh}); err != nil {
			return discard(ErrUnavailable)
		}
	}
	return nil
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
	if done, err := ended(ctx, r.Session.MustId()); err != nil {
		return Identity{}, err
	} else if done {
		return Identity{}, ErrNoSession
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
	// Only a token issued for this session id counts; the original JWT
	// middleware may store any valid access token in the session.
	if mine, err := issued(ctx, r.Session.MustId(), claims.ID); err != nil {
		return Identity{}, err
	} else if !mine {
		return Identity{}, ErrNoSession
	}
	row, err := liveAdmin(ctx, account)
	if err != nil {
		return Identity{}, err
	}
	return Identity{AccountID: row.AccountId, Username: row.Username, ExpiresAt: claims.ExpiresAt.Unix()}, nil
}

// RestoreHook is nil in production. Tests set it to pause a restore at a
// named stage ("issued", "recorded", "checked") and interleave a logout deterministically.
var RestoreHook func(stage string)

func hook(stage string) {
	if RestoreHook != nil {
		RestoreHook(stage)
	}
}

// Restore re-issues the original login session from the stored refresh token
// for the console front end. The refresh token is consumed atomically, so
// concurrent restores of one session yield exactly one new token pair.
func Restore(r *ghttp.Request) (service.Session, error) {
	if !singleSession(r) {
		return service.Session{}, ErrNoSession
	}
	ctx := r.Context()
	sid := r.Session.MustId()
	account, access, refresh, err := stored(r)
	if err != nil {
		return service.Session{}, err
	}
	if done, err := ended(ctx, sid); err != nil {
		return service.Session{}, err
	} else if done {
		return service.Session{}, ErrNoSession
	}
	claims, err := service.JWT().ParseRefreshToken(refresh)
	if err != nil || claims.AccountId != account || claims.ApiToken || claims.ID == "" || claims.ExpiresAt == nil {
		return service.Session{}, ErrNoSession
	}
	if mine, err := issued(ctx, sid, claims.ID); err != nil {
		return service.Session{}, err
	} else if !mine {
		return service.Session{}, ErrNoSession
	}
	row, err := liveAdmin(ctx, account)
	if err != nil {
		return service.Session{}, err
	}
	if spent, err := consume(ctx, claims); err != nil {
		return service.Session{}, err
	} else if !spent {
		return service.Session{}, ErrNoSession
	}
	session, err := service.IssueSession(ctx, row, true)
	if err != nil {
		return service.Session{}, ErrUnavailable
	}
	hook("issued")
	discard := func(cause error) (service.Session, error) {
		_ = revoke(session.Token)
		_ = revoke(session.RefreshToken)
		return service.Session{}, cause
	}
	if err := record(ctx, sid, session.Token, session.RefreshToken); err != nil {
		return discard(err)
	}
	hook("recorded")
	if done, err := ended(ctx, sid); err != nil {
		return discard(err)
	} else if done {
		return discard(ErrNoSession)
	}
	hook("checked")
	if err := revoke(access); err != nil {
		return discard(err)
	}
	if err := r.Session.SetMap(map[string]interface{}{keyAccess: session.Token, keyRefresh: session.RefreshToken}); err != nil {
		return discard(ErrUnavailable)
	}
	setCookie(r, sid, cookieAge())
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

// End marks the session id ended, revokes every token ever recorded for it
// and the stored pair, empties the session and clears the parent-domain
// cookie. It is used by both logout paths and fails closed: on any storage or
// revocation error nothing claims success. Once marked, the id never
// authenticates again even if a concurrent request writes its session back.
func End(r *ghttp.Request) error {
	ctx := r.Context()
	data, err := r.Session.Data()
	if err != nil {
		return ErrUnavailable
	}
	sid := r.Session.MustId()
	if sid != "" {
		if err := g.Redis().SetEX(ctx, endedPrefix+sid, 1, int64(stateTTL().Seconds())); err != nil {
			return ErrUnavailable
		}
		if err := revokeIssued(ctx, sid); err != nil {
			return err
		}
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
