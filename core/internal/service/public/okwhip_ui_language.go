package public

import (
	"net/http"
	"os"
)

// Keep these exact API-key send routes in sync with authz.PublicEndpoints.
// They retain the historical English wire fallback; unconfigured console and
// other JWT routes default to Chinese. Explicit preferences are resolved first.
func defaultContextLanguage(method, path string) string {
	if method == http.MethodPost {
		switch path {
		case "/api/batch_mail/api/send", "/api/batch_mail/api/batch_send":
			return "en"
		case "/api/okwhip/v1/send_many":
			if os.Getenv("BILLIONMAIL_OKWHIP_BM1_ENABLED") == "true" {
				return "en"
			}
		}
	}
	return "zh"
}
