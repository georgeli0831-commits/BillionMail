package whatsappcloud

import (
	"errors"
	"io"
	"net/http"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

// Register binds the Meta webhook as exact routes outside the JWT group: the
// GET subscription check and the signed POST delivery each verify themselves.
// Unconfigured means 404 and nothing stored. Responses never echo content.
func Register(s *ghttp.Server) {
	s.BindHandler("GET:"+WebhookPath, func(r *ghttp.Request) {
		noStore(r)
		challenge, err := Verify(r.URL.Query().Get("hub.mode"), r.URL.Query().Get("hub.verify_token"), r.URL.Query().Get("hub.challenge"))
		if err != nil {
			r.Response.WriteStatusExit(statusFor(err))
		}
		r.Response.Header().Set("Content-Type", "text/plain; charset=utf-8")
		r.Response.Write(challenge)
	})
	s.BindHandler("POST:"+WebhookPath, func(r *ghttp.Request) {
		noStore(r)
		if r.ContentLength > MaxBody {
			r.Response.WriteStatusExit(http.StatusRequestEntityTooLarge)
		}
		raw, err := io.ReadAll(io.LimitReader(r.Request.Body, MaxBody+1))
		if err != nil {
			r.Response.WriteStatusExit(http.StatusBadRequest)
		}
		summary, err := Receive(r.Context(), g.DB(), raw, r.Header.Get("X-Hub-Signature-256"))
		if err != nil {
			r.Response.WriteStatusExit(statusFor(err))
		}
		r.Response.WriteJson(g.Map{"received": true, "messages": summary.Messages, "statuses": summary.Statuses})
	})
}

func noStore(r *ghttp.Request) {
	r.Response.Header().Set("Cache-Control", "no-store")
	r.Response.Header().Set("Referrer-Policy", "no-referrer")
}

func statusFor(err error) int {
	switch {
	case errors.Is(err, ErrDisabled):
		return http.StatusNotFound
	case errors.Is(err, ErrSignature):
		return http.StatusUnauthorized
	case errors.Is(err, ErrTooLarge):
		return http.StatusRequestEntityTooLarge
	case errors.Is(err, ErrPayload):
		return http.StatusBadRequest
	}
	return http.StatusServiceUnavailable
}
