// Okwhip modification, 2026-11-30: optional sign-in entry points that issue
// the original account session.
package v1

import (
	rbacv1 "billionmail-core/api/rbac/v1"
	"billionmail-core/internal/service/okwhip/sso"
	"billionmail-core/utility/types/api_v1"

	"github.com/gogf/gf/v2/frame/g"
)

type MethodsReq struct {
	g.Meta `path:"/okwhip/auth/methods" method:"get" tags:"Authentication" summary:"Available sign-in methods"`
}
type MethodsRes struct {
	api_v1.StandardRes
	Data sso.Methods `json:"data"`
}

type GoogleStartReq struct {
	g.Meta `path:"/okwhip/auth/google/start" method:"post" tags:"Authentication" summary:"Start Google sign-in"`
}
type GoogleBindStartReq struct {
	g.Meta   `path:"/okwhip/auth/google/bind" method:"post" tags:"Authentication" summary:"Start binding Google to the signed-in account"`
	Password string `json:"password" v:"required|max-length:256"`
}
type GoogleStartRes struct {
	api_v1.StandardRes
	Data struct {
		URL string `json:"url"`
	} `json:"data"`
}

type GoogleCallbackReq struct {
	g.Meta `path:"/okwhip/auth/google/callback" method:"get" tags:"Authentication" summary:"Google redirect target"`
}
type RedirectRes struct{}

type ExchangeReq struct {
	g.Meta `path:"/okwhip/auth/exchange" method:"post" tags:"Authentication" summary:"Exchange a single-use sign-in ticket"`
	Ticket string `json:"ticket" v:"required|length:16,128"`
}

// CFLoginReq / CFBindReq are the only paths the Cloudflare Access application
// protects. They are reached by top-level navigation, never by XHR.
type CFLoginReq struct {
	g.Meta `path:"/okwhip/auth/cf/login" method:"get" tags:"Authentication" summary:"Cloudflare Access sign-in (top-level navigation)"`
}
type CFBindReq struct {
	g.Meta `path:"/okwhip/auth/cf/bind" method:"get" tags:"Authentication" summary:"Finish binding Cloudflare Access (top-level navigation)"`
}
type AccessBindPrepareReq struct {
	g.Meta   `path:"/okwhip/auth/access/prepare" method:"post" tags:"Authentication" summary:"Prepare binding Cloudflare Access to the signed-in account"`
	Password string `json:"password" v:"required|max-length:256"`
}

type IdentitiesReq struct {
	g.Meta `path:"/okwhip/auth/identities" method:"get" tags:"Authentication" summary:"Bound sign-in identities of the signed-in account"`
}
type IdentitiesRes struct {
	api_v1.StandardRes
	Data struct {
		Email      string         `json:"email"`
		Methods    sso.Methods    `json:"methods"`
		Identities []sso.Identity `json:"identities"`
	} `json:"data"`
}

type UnbindReq struct {
	g.Meta   `path:"/okwhip/auth/unbind" method:"post" tags:"Authentication" summary:"Remove one bound sign-in identity"`
	Provider string `json:"provider" v:"required|in:google,cloudflare_access"`
	Password string `json:"password" v:"required|max-length:256"`
}

// BindCommitReq finishes a bind with the current JWT session.
type BindCommitReq struct {
	g.Meta `path:"/okwhip/auth/bind/commit" method:"post" tags:"Authentication" summary:"Commit a pending sign-in binding with the current session"`
	Ticket string `json:"ticket" v:"required|length:16,128"`
}

// LoginEmailReq sets the signed-in account's own login email.
type LoginEmailReq struct {
	g.Meta   `path:"/okwhip/auth/email" method:"post" tags:"Authentication" summary:"Set the signed-in account's login email"`
	Email    string `json:"email" v:"required|max-length:254"`
	Password string `json:"password" v:"required|max-length:256"`
}
type LoginEmailRes struct {
	api_v1.StandardRes
	Data struct {
		Email string `json:"email"`
	} `json:"data"`
}

type LoginRes = rbacv1.LoginRes
type StandardRes struct{ api_v1.StandardRes }
