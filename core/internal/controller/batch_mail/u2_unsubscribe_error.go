package batch_mail

import (
	"context"
	"net/http"
	"time"

	"billionmail-core/internal/service/okwhip/unsubscribe"
	"github.com/gogf/gf/v2/frame/g"
)

func markUnavailableUnsubscribe(ctx context.Context, err error) {
	if !unsubscribe.Enabled() || !unsubscribe.IsUnavailable(err) {
		return
	}
	if r := g.RequestFromCtx(ctx); r != nil {
		r.Response.Header().Set("Retry-After", "60")
		r.Response.Header().Set("Cache-Control", "no-store")
		r.Response.WriteHeader(http.StatusServiceUnavailable)
	}
	g.Log().Warningf(ctx, "unsubscribe unavailable time=%s reason=storage", time.Now().UTC().Format(time.RFC3339))
}
