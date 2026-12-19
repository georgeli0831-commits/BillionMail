package abtracking

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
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
	return method == http.MethodGet && path == PublicPath
}

func Register(server *ghttp.Server) {
	server.BindHandler("GET:"+PublicPath, func(r *ghttp.Request) {
		serve(r.Response.BufferWriter, r.Request, func(ctx context.Context, token string) (string, error) {
			return trackingEvent(ctx, g.DB(), token, time.Now())
		})
	})
}

func serve(w http.ResponseWriter, r *http.Request, lookup func(context.Context, string) (string, error)) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !PublicRequest(r.Method, r.URL.Path) || r.URL.RawPath != "" {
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
