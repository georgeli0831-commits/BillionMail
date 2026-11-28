package batch_mail

import (
	v1 "billionmail-core/api/batch_mail/v1"
	"billionmail-core/internal/service/okwhip/console"
	"context"
	"github.com/gogf/gf/v2/frame/g"
)

func (c *ControllerV1) TaskOverview(ctx context.Context, req *v1.TaskOverviewReq) (*v1.TaskOverviewRes, error) {
	return console.New(g.DB()).TaskOverview(ctx, console.UIPrincipal(ctx), req)
}
