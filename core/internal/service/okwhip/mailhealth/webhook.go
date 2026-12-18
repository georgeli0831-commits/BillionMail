package mailhealth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

const webhookPath = "/api/okwhip/resend/feedback"
const secretEnv = "BILLIONMAIL_OKWHIP_RESEND_WEBHOOK_SECRET"

func feedbackSecret() []byte {
	raw, ok := strings.CutPrefix(os.Getenv(secretEnv), "whsec_")
	secret, err := base64.StdEncoding.Strict().DecodeString(raw)
	if !ok || err != nil || len(secret) < 24 {
		return nil
	}
	return secret
}
func feedbackConfigured() bool { return len(feedbackSecret()) > 0 }
func PublicRequest(method, path string) bool {
	return method == http.MethodPost && path == webhookPath && feedbackConfigured()
}

// Svix signs the exact request bytes. Redeliveries may have new transport
// IDs, so the database also deduplicates by receipt and event kind.
func verifyFeedback(h http.Header, body []byte, now time.Time) (Event, error) {
	key := feedbackSecret()
	id, ts := h.Get("Svix-Id"), h.Get("Svix-Timestamp")
	stamp, err := strconv.ParseInt(ts, 10, 64)
	if len(key) == 0 || id == "" || len(id) > 200 || strings.Contains(id, ".") || err != nil || stamp < now.Unix()-300 || stamp > now.Unix()+300 {
		return Event{}, ErrInvalid
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + ts + "."))
	mac.Write(body)
	expected := mac.Sum(nil)
	valid := false
	for _, sig := range strings.Fields(h.Get("Svix-Signature")) {
		if value, ok := strings.CutPrefix(sig, "v1,"); ok {
			raw, e := base64.StdEncoding.Strict().DecodeString(value)
			if e == nil && hmac.Equal(raw, expected) {
				valid = true
				break
			}
		}
	}
	if !valid {
		return Event{}, ErrInvalid
	}
	var p struct {
		Type string `json:"type"`
		Data struct {
			EmailID string `json:"email_id"`
			Bounce  struct {
				Type string `json:"type"`
			} `json:"bounce"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &p) != nil || p.Data.EmailID == "" {
		return Event{}, ErrInvalid
	}
	e := Event{Line: Resend, Reference: p.Data.EmailID}
	switch p.Type {
	case "email.complained":
		e.Kind = "complaint"
	case "email.bounced":
		// An unknown category can be reviewed later. Only an explicit
		// permanent failure warrants an automatic global suppression.
		if strings.EqualFold(p.Data.Bounce.Type, "Permanent") {
			e.Kind = "hard_bounce"
		} else {
			e.Kind = "soft_bounce"
		}
	}
	return e, nil
}

func Register(server *ghttp.Server) {
	if !feedbackConfigured() {
		return
	}
	server.BindHandler("POST:"+webhookPath, func(r *ghttp.Request) {
		r.Response.Header().Set("Cache-Control", "no-store")
		const max = 64 << 10
		if r.URL.RawQuery != "" || r.ContentLength > max {
			r.Response.WriteHeader(400)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, max+1))
		if err != nil || len(body) > max {
			r.Response.WriteHeader(400)
			return
		}
		event, err := verifyFeedback(r.Header, body, time.Now())
		if err != nil {
			r.Response.WriteHeader(401)
			return
		}
		if event.Kind != "" {
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()
			if _, err = Record(ctx, g.DB(), 0, event); err != nil {
				r.Response.WriteHeader(503)
				return
			}
		}
		r.Response.WriteHeader(204)
	})
}
