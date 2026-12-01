package askai

import (
	v1 "billionmail-core/api/askai/v1"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/console"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"context"
	"fmt"
	"github.com/gogf/gf/v2/frame/g"
)

func (c *ControllerV1) LocalSearchGet(ctx context.Context, req *v1.LocalSearchGetReq) (res *v1.LocalSearchRes, err error) {
	res = &v1.LocalSearchRes{}
	res.Data, err = sourcingsearch.GetLocalSearchConfig(req.Provider)
	if err == nil {
		res.SetSuccess("搜索配置已读取")
	}
	return res, err
}
func (c *ControllerV1) LocalSearchSet(ctx context.Context, req *v1.LocalSearchSetReq) (res *v1.LocalSearchRes, err error) {
	res = &v1.LocalSearchRes{}
	res.Data, err = sourcingsearch.SetLocalSearchConfig(req.Enabled, req.APIKey, req.Provider)
	if err == nil {
		res.SetSuccess("搜索配置已保存；尚未执行搜索")
	}
	return res, err
}

func (c *ControllerV1) LocalSearchPreview(ctx context.Context, req *v1.LocalSearchPreviewReq) (res *v1.LocalSearchRes, err error) {
	res = &v1.LocalSearchRes{}
	principal := console.UIPrincipal(ctx)
	if authz.Authorize(ctx, g.DB(), principal, authz.LocalAIManage) != nil {
		return res, authz.ErrActionDenied
	}
	res.Data, err = sourcingsearch.RecordPreview(ctx, g.DB(), fmt.Sprintf("ui:%d:%s", principal.AccountID, req.RequestID), sourcingsearch.LocalProviderQuery{Provider: req.Provider, Query: req.Query, Domain: req.Domain, Count: req.Count, Country: req.Country, SearchLang: req.SearchLang, ContactChannel: req.ContactChannel}, sourcingsearch.PreviewLocalProvider)
	if err == nil && authz.Authorize(ctx, g.DB(), principal, authz.LocalAIManage) != nil {
		return &v1.LocalSearchRes{}, authz.ErrActionDenied
	}
	if err == nil {
		res.SetSuccess("搜索完成，仅临时展示，未保存客户")
	}
	return res, err
}
