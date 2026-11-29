package batch_mail

import (
	v1 "billionmail-core/api/batch_mail/v1"
	"billionmail-core/internal/service/okwhip/console"
	"context"
	"github.com/gogf/gf/v2/frame/g"
)

func (c *ControllerV1) ApiOverviewStats(ctx context.Context, req *v1.ApiOverviewStatsReq) (*v1.ApiOverviewStatsRes, error) {
	return console.New(g.DB()).APIOverviewStats(ctx, console.UIPrincipal(ctx), req)
}
