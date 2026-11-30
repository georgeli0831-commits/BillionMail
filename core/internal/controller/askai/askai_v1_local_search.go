package askai

import (
	v1 "billionmail-core/api/askai/v1"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"context"
)

func (c *ControllerV1) LocalSearchGet(ctx context.Context, req *v1.LocalSearchGetReq) (res *v1.LocalSearchRes, err error) {
	res = &v1.LocalSearchRes{}
	res.Data, err = sourcingsearch.GetLocalSearchConfig()
	if err == nil {
		res.SetSuccess("搜索配置已读取")
	}
	return res, err
}
func (c *ControllerV1) LocalSearchSet(ctx context.Context, req *v1.LocalSearchSetReq) (res *v1.LocalSearchRes, err error) {
	res = &v1.LocalSearchRes{}
	res.Data, err = sourcingsearch.SetLocalSearchConfig(req.Enabled, req.APIKey)
	if err == nil {
		res.SetSuccess("搜索配置已保存；尚未执行搜索")
	}
	return res, err
}

func (c *ControllerV1) LocalSearchPreview(ctx context.Context, req *v1.LocalSearchPreviewReq) (res *v1.LocalSearchRes, err error) {
	res = &v1.LocalSearchRes{}
	res.Data, err = sourcingsearch.PreviewLocalSearch(ctx, sourcingsearch.BraveQuery{Query: req.Query, Count: req.Count, Country: req.Country, SearchLang: req.SearchLang})
	if err == nil {
		res.SetSuccess("搜索完成，仅临时展示，未保存客户")
	}
	return res, err
}
