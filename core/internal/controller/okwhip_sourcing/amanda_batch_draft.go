package okwhip_sourcing

import (
	"context"

	v1 "billionmail-core/api/okwhip_sourcing/v1"
	"billionmail-core/internal/service/okwhip/outreach"
)

func (c *ControllerV1) MailAmandaBatchDraft(ctx context.Context, _ *v1.MailAmandaBatchDraftReq) (*v1.Response, error) {
	return healthAdmin(ctx, outreach.AmandaBatchDraft)
}
