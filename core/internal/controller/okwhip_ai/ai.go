package okwhip_ai

import (
	v1 "billionmail-core/api/okwhip_ai/v1"
	sourcingv1 "billionmail-core/api/okwhip_sourcing/v1"
	"billionmail-core/internal/controller/okwhip_sourcing"
	"billionmail-core/internal/service/okwhip/authz"
	"context"
)

type ControllerV1 struct{}

func NewV1() *ControllerV1 { return &ControllerV1{} }
func (c *ControllerV1) Start(ctx context.Context, req *v1.StartReq) (*sourcingv1.Response, error) {
	return okwhip_sourcing.Invoke(ctx, authz.SourcingAIStart)
}
func (c *ControllerV1) Get(ctx context.Context, req *v1.GetReq) (*sourcingv1.Response, error) {
	return okwhip_sourcing.Invoke(ctx, authz.SourcingAIGet)
}
func (c *ControllerV1) Result(ctx context.Context, req *v1.ResultReq) (*sourcingv1.Response, error) {
	return okwhip_sourcing.Invoke(ctx, authz.SourcingAIResult)
}
func (c *ControllerV1) Cancel(ctx context.Context, req *v1.CancelReq) (*sourcingv1.Response, error) {
	return okwhip_sourcing.Invoke(ctx, authz.SourcingAICancel)
}
func (c *ControllerV1) Metadata(ctx context.Context, req *v1.MetadataReq) (*sourcingv1.Response, error) {
	return okwhip_sourcing.Invoke(ctx, authz.SourcingAIMetadata)
}
