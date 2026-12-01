package okwhip_sourcing

import (
	v1 "billionmail-core/api/okwhip_sourcing/v1"
	"billionmail-core/internal/service/okwhip/authz"
	"context"
)

func (c *ControllerV1) LabelsList(ctx context.Context, req *v1.LabelsListReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingLabelsList)
}
func (c *ControllerV1) LabelsSave(ctx context.Context, req *v1.LabelsSaveReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingLabelsSave)
}
func (c *ControllerV1) LabelsArchive(ctx context.Context, req *v1.LabelsArchiveReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingLabelsArchive)
}
