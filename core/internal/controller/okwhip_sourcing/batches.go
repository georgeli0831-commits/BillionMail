package okwhip_sourcing

import (
	v1 "billionmail-core/api/okwhip_sourcing/v1"
	"billionmail-core/internal/service/okwhip/authz"
	"context"
)

func (c *ControllerV1) BatchesList(ctx context.Context, req *v1.BatchesListReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingBatchesList)
}
func (c *ControllerV1) CustomsDefault(ctx context.Context, req *v1.CustomsDefaultReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingCustomsDefault)
}

func (c *ControllerV1) BatchCompanies(ctx context.Context, req *v1.BatchCompaniesReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingBatchCompanies)
}

func (c *ControllerV1) BatchMailPreview(ctx context.Context, req *v1.BatchMailPreviewReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingBatchMailPreview)
}
func (c *ControllerV1) BatchMailReviewSubmit(ctx context.Context, req *v1.BatchMailReviewSubmitReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingBatchMailReviewSubmit)
}
func (c *ControllerV1) BatchMailReviewList(ctx context.Context, req *v1.BatchMailReviewListReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingBatchMailReviewList)
}
func (c *ControllerV1) BatchMailReviewGet(ctx context.Context, req *v1.BatchMailReviewGetReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingBatchMailReviewGet)
}
