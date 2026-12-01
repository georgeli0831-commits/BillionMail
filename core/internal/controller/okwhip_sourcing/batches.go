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
