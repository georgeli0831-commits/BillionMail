package abtracking

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"strings"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

var transparentPixel = func() []byte {
	var imageBytes bytes.Buffer
	_ = png.Encode(&imageBytes, image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	return imageBytes.Bytes()
}()

func PublicRequest(method, path string) bool {
	return (method == http.MethodGet || method == http.MethodHead) && path == PublicPath
}

func Register(server *ghttp.Server) {
	handler := func(r *ghttp.Request) {
		if strings.HasPrefix(r.URL.RawQuery, "m=") {
			AmandaHandler(g.DB()).ServeHTTP(r.Response.BufferWriter, r.Request)
			return
		}
		serve(r.Response.BufferWriter, r.Request, func(ctx context.Context, token string) (string, error) {
			return trackingEvent(ctx, g.DB(), token, time.Now())
		})
	}
	server.BindHandler("GET:"+PublicPath, handler)
	server.BindHandler("HEAD:"+PublicPath, handler)
}

func trackingHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func serve(w http.ResponseWriter, r *http.Request, lookup func(context.Context, string) (string, error)) {
	trackingHeaders(w)
	if r.Method != http.MethodGet || r.URL.Path != PublicPath || r.URL.RawPath != "" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	token := requestToken(r.URL.RawQuery)
	if token == "" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	event, err := lookup(ctx, token)
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	switch event {
	case "open":
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(transparentPixel)
	case "click":
		w.Header().Set("Location", WholesaleURL)
		w.WriteHeader(http.StatusFound)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}
