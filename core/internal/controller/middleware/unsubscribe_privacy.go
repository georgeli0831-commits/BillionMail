package middleware

import (
	"net/http"

	"billionmail-core/internal/service/okwhip/abtracking"
	"github.com/gogf/gf/v2/net/ghttp"
)

// UnsubscribePrivacy removes bearer links from framework access/error logs only
// after handlers finish reading them. Install with the AfterServe hook for static pages.
func UnsubscribePrivacy(r *ghttp.Request) {
	if IsUnsubscribePath(r.URL.Path) || IsAuthSecretPath(r.URL.Path) {
		defer RedactUnsubscribeRequest(r)
	}
	r.Middleware.Next()
}

// RedactUnsubscribeRequest also serves as an AfterServe hook because GoFrame
// serves static files before executing server middleware.
func RedactUnsubscribeRequest(r *ghttp.Request) {
	if IsAuthSecretPath(r.URL.Path) {
		// OAuth code/state and single-use sign-in tickets never reach logs.
		r.URL.RawQuery = ""
		r.URL.ForceQuery = false
		r.RequestURI = r.URL.Path
		r.Header.Del("Referer")
		r.Header.Del("Cf-Access-Jwt-Assertion")
		if r.URL.Path == abtracking.PublicPath {
			r.Header.Set("User-Agent", "public-ab-tracking")
			// This runs after the request chain. GoFrame's logger resolves
			// GetClientIp from X-Forwarded-For first. The public GET/HEAD
			// handlers must not cache that value before this redaction.
			if abtracking.PublicRequest(r.Method, r.URL.Path) {
				r.Header.Set("X-Forwarded-For", "0.0.0.0")
				r.Header.Del("X-Real-IP")
				r.Header.Del("Cf-Connecting-IP")
			}
		}
		return
	}
	if !IsUnsubscribePath(r.URL.Path) {
		return
	}
	r.URL.RawQuery = ""
	r.URL.ForceQuery = false
	r.RequestURI = r.URL.Path
	r.Header.Del("Referer")
	r.Header.Set("User-Agent", "public-unsubscribe")
}

func IsUnsubscribePath(path string) bool {
	switch path {
	case "/api/okwhip/unsubscribe", "/api/unsubscribe", "/api/unsubscribe_new", "/api/unsubscribe/user_group", "/unsubscribe.html", "/unsubscribe_new.html", "/unsubscribe_success.html":
		return true
	default:
		return false
	}
}

// IsPublicUnsubscribeRequest is shared by safe-path and IP-console guards.
func IsPublicUnsubscribeRequest(method, path string) bool {
	return path == "/api/okwhip/unsubscribe" && (method == http.MethodGet || method == http.MethodPost)
}

// IsAuthSecretPath lists sign-in URLs whose query can carry a credential
// (okwhip modification, 2026-11-30). /login and /settings/account-security are
// the SPA pages that receive single-use login and bind tickets.
func IsAuthSecretPath(path string) bool {
	switch path {
	case "/login", "/settings/account-security", "/api/okwhip/auth/google/callback", "/api/okwhip/auth/cf/login", "/api/okwhip/auth/cf/bind",
		abtracking.PublicPath,
		"/api/okwhip/v1/sourcing/batches/mail_health_mailbox",
		"/api/okwhip/v1/sourcing/batches/mail_health_check",
		"/api/okwhip/v1/sourcing/batches/mail_health_sync",
		"/api/okwhip/v1/sourcing/batches/mail_amanda_inbox",
		"/api/okwhip/v1/sourcing/batches/mail_amanda_preferences",
		"/api/okwhip/v1/sourcing/batches/mail_amanda_ai_draft",
		"/api/okwhip/v1/sourcing/batches/mail_amanda_compose_draft",
		"/api/okwhip/v1/sourcing/batches/mail_amanda_batch_draft",
		"/api/okwhip/v1/sourcing/batches/mail_amanda_followup",
		"/api/okwhip/v1/sourcing/batches/mail_amanda_send_index",
		"/api/okwhip/v1/sourcing/batches/mail_amanda_engagement",
		"/api/okwhip/v1/sourcing/batches/mail_amanda_domain_check",
		"/api/okwhip/v1/sourcing/batches/mail_amanda_groups",
		"/api/okwhip/v1/sourcing/batches/mail_amanda_threads",
		"/api/okwhip/v1/sourcing/batches/mail_amanda_reply_preview",
		"/api/okwhip/v1/sourcing/batches/mail_amanda_reply_dispatch",
		"/api/okwhip/v1/sourcing/batches/mail_amanda_limit",
		"/api/okwhip/v1/sourcing/batches/mail_amanda_self_test",
		"/api/okwhip/v1/sourcing/batches/mail_amanda_status",
		"/api/okwhip/v1/sourcing/batches/mail_amanda_preview",
		"/api/okwhip/v1/sourcing/batches/mail_amanda_schedule",
		"/api/okwhip/v1/sourcing/batches/mail_amanda_dispatch",
		"/api/okwhip/resend/feedback",
		// WhatsApp Cloud API subscription check carries hub.verify_token (2026-12-01).
		"/api/okwhip/whatsapp/webhook":
		return true
	default:
		return false
	}
}
