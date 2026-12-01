package askai

import (
	v1 "billionmail-core/api/askai/v1"
	"billionmail-core/internal/service/askai"
	"context"
)

func (c *ControllerV1) DiscoverModels(ctx context.Context, req *v1.DiscoverModelsReq) (res *v1.DiscoverModelsRes, err error) {
	res = &v1.DiscoverModelsRes{}
	result, err := askai.DiscoverModels(ctx, req.SupplierName)
	if err != nil {
		res.SetError(err)
		return res, nil
	}
	res.Data = result
	res.SetSuccess("模型列表已读取；尚未执行生成测试")
	return res, nil
}
