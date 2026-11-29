package okwhip_search

import (
	v1 "billionmail-core/api/okwhip_search/v1"
	sourcingv1 "billionmail-core/api/okwhip_sourcing/v1"
	"billionmail-core/internal/controller/okwhip_sourcing"
	"billionmail-core/internal/service/okwhip/authz"
	"context"
)

type ControllerV1 struct{}

func NewV1() *ControllerV1 { return &ControllerV1{} }
func (c *ControllerV1) Start(ctx context.Context, req *v1.StartReq) (*sourcingv1.Response, error) {
	return okwhip_sourcing.Invoke(ctx, authz.SourcingSearchStart)
}
func (c *ControllerV1) Get(ctx context.Context, req *v1.GetReq) (*sourcingv1.Response, error) {
	return okwhip_sourcing.Invoke(ctx, authz.SourcingSearchGet)
}
func (c *ControllerV1) Results(ctx context.Context, req *v1.ResultsReq) (*sourcingv1.Response, error) {
	return okwhip_sourcing.Invoke(ctx, authz.SourcingSearchResults)
}
func (c *ControllerV1) ProviderStatus(ctx context.Context, req *v1.ProviderStatusReq) (*sourcingv1.Response, error) {
	return okwhip_sourcing.Invoke(ctx, authz.SourcingSearchProviderStatus)
}
func (c *ControllerV1) Discover(ctx context.Context, req *v1.DiscoverReq) (*sourcingv1.Response, error) {
	return okwhip_sourcing.Invoke(ctx, authz.SourcingSearchDiscover)
}
func (c *ControllerV1) DiscoveryGet(ctx context.Context, req *v1.DiscoveryGetReq) (*sourcingv1.Response, error) {
	return okwhip_sourcing.Invoke(ctx, authz.SourcingSearchDiscoveryGet)
}
