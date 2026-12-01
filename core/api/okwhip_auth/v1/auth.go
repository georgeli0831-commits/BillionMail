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

// SettingsReq returns the owner's optional sign-in configuration. The Google
// client secret is never included, only whether one is stored.
type SettingsReq struct {
	g.Meta `path:"/okwhip/auth/settings" method:"get" tags:"Authentication" summary:"Optional sign-in configuration (no secrets)"`
}
type SettingsRes struct {
	api_v1.StandardRes
	Data sso.SettingsView `json:"data"`
}

// SettingsSaveReq stores the optional sign-in configuration after the current
// administrator's password is re-checked. An empty google_client_secret keeps
// the stored secret.
type SettingsSaveReq struct {
	g.Meta            `path:"/okwhip/auth/settings/save" method:"post" tags:"Authentication" summary:"Save optional sign-in configuration"`
	GoogleEnabled     bool     `json:"google_enabled"`
	GoogleClientID    string   `json:"google_client_id" v:"max-length:128"`
	GoogleSecret      string   `json:"google_client_secret" v:"max-length:4096"`
	ClearGoogleSecret bool     `json:"clear_google_secret"`
	AccessEnabled     bool     `json:"access_enabled"`
	AccessTeamDomain  string   `json:"access_team_domain" v:"max-length:253"`
	AccessAUD         string   `json:"access_aud" v:"max-length:64"`
	AllowedEmails     []string `json:"allowed_emails"`
	Password          string   `json:"password" v:"required|max-length:256"`
}
