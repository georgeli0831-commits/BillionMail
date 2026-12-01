package workspace

import (
	"errors"
	"net/http"
	"strings"

	rbacv1 "billionmail-core/api/rbac/v1"
	"billionmail-core/internal/service/okwhip/sso"
	service "billionmail-core/internal/service/rbac"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

// Register binds the three exact routes outside the JWT/RBAC API group: each
// handler verifies the session itself. Nothing else under /api/okwhip/auth is
// exempted. With the mode off the routes answer 404.
func Register(s *ghttp.Server) {
	s.BindHandler("POST:"+InspectPath, func(r *ghttp.Request) { serve(r, inspect) })
	s.BindHandler("POST:"+RestorePath, func(r *ghttp.Request) { serve(r, restore) })
	s.BindHandler("POST:"+LogoutPath, func(r *ghttp.Request) { serve(r, logout) })
}

type result struct {
	status int
	data   interface{}
}

func serve(r *ghttp.Request, fn func(*ghttp.Request) result) {
	r.Response.Header().Set("Cache-Control", "no-store")
	r.Response.Header().Set("Referrer-Policy", "no-referrer")
	res := result{status: http.StatusNotFound}
	if Enabled() {
		res = fn(r)
	}
	msg := map[int]string{200: "", 401: "unauthorized", 403: "forbidden", 404: "not found", 503: "unavailable"}[res.status]
	r.Response.WriteHeader(res.status)
	r.Response.WriteJson(g.Map{"success": res.status == 200, "code": map[bool]int{true: 0, false: res.status}[res.status == 200], "msg": msg, "data": res.data})
	r.ExitAll()
}

func failure(err error) result {
	if errors.Is(err, ErrUnavailable) {
		return result{status: http.StatusServiceUnavailable}
	}
	return result{status: http.StatusUnauthorized}
}

// serverCall accepts only the N2O admin server: no browser Origin and no
// fetch metadata, a bodyless or empty JSON request.
func serverCall(r *ghttp.Request) bool {
	if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" || r.Header.Get("Sec-Fetch-Mode") != "" {
		return false
	}
	body := strings.TrimSpace(r.GetBodyString())
	return body == "" || body == "{}"
}

// sameOriginJSON accepts only the console front end.
func sameOriginJSON(r *ghttp.Request) bool {
	public, err := sso.PublicURL()
	media := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]))
	site := r.Header.Get("Sec-Fetch-Site")
	return err == nil && r.Header.Get("Origin") == public && (site == "" || site == "same-origin") && media == "application/json" && r.Header.Get("X-Okwhip-Login") == "1"
}

func inspect(r *ghttp.Request) result {
	if !serverCall(r) {
		return result{status: http.StatusForbidden}
	}
	identity, err := Inspect(r)
	if err != nil {
		return failure(err)
	}
	return result{status: http.StatusOK, data: identity}
}

func restore(r *ghttp.Request) result {
	if !sameOriginJSON(r) {
		return result{status: http.StatusForbidden}
	}
	session, err := Restore(r)
	if err != nil {
		return failure(err)
	}
	var res rbacv1.LoginRes
	fill(&res, session)
	return result{status: http.StatusOK, data: res.Data}
}

// logout accepts the N2O admin server and the console front end. The console
// path relies only on the session cookie, so another tab having rotated the
// Bearer token cannot stop a real sign-out.
func logout(r *ghttp.Request) result {
	if !serverCall(r) && !sameOriginJSON(r) {
		return result{status: http.StatusForbidden}
	}
	if singleSession(r) {
		if err := End(r); err != nil {
			return failure(err)
		}
	} else {
		clearCookie(r)
	}
	return result{status: http.StatusOK, data: g.Map{"logged_out": true}}
}

// fill mirrors the original login response data.
func fill(res *rbacv1.LoginRes, session service.Session) {
	res.Data.Token = session.Token
	res.Data.RefreshToken = session.RefreshToken
	res.Data.TTL = session.TTL
	res.Data.AccountInfo.Id = session.Account.AccountId
	res.Data.AccountInfo.Username = session.Account.Username
	res.Data.AccountInfo.Email = session.Account.Email
	res.Data.AccountInfo.Status = session.Account.Status
	res.Data.AccountInfo.Lang = session.Account.Language
}
