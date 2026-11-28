package okwhip_unsubscribe

import (
	"bytes"
	_ "embed"
	"github.com/gogf/gf/v2/net/ghttp"
	"html/template"
	"net/http"
)

type pageData struct {
	Title, Message, Token, JWT, Button string
	Confirm                            bool
}

//go:embed templates/unsubscribe.html
var publicPageHTML string
var publicPage = template.Must(template.New("unsubscribe").Parse(publicPageHTML))

func headers(r *ghttp.Request) {
	r.Response.Header().Set("Cache-Control", "no-store")
	r.Response.Header().Set("Referrer-Policy", "no-referrer")
	r.Response.Header().Set("X-Robots-Tag", "noindex, nofollow")
	r.Response.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	r.Response.Header().Set("X-Content-Type-Options", "nosniff")
}
func renderPage(r *ghttp.Request, status int, data pageData) {
	headers(r)
	var body bytes.Buffer
	if publicPage.Execute(&body, data) != nil {
		r.Response.WriteStatus(http.StatusInternalServerError, "Unable to display unsubscribe form")
		return
	}
	r.Response.Header().Set("Content-Type", "text/html; charset=utf-8")
	r.Response.WriteHeader(status)
	r.Response.Write(body.String())
}
func success(r *ghttp.Request) {
	headers(r)
	r.Response.Header().Set("Content-Type", "text/plain; charset=utf-8")
	r.Response.WriteHeader(http.StatusOK)
	r.Response.Write("Your unsubscribe request has been recorded. No further action is needed.")
}
