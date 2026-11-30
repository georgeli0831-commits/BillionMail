package askai

import (
	v1 "billionmail-core/api/askai/v1"
	"billionmail-core/internal/service/askai"
	"context"
)

func (c *ControllerV1) GenerateTest(ctx context.Context, req *v1.GenerateTestReq) (res *v1.GenerateTestRes, err error) {
	res = &v1.GenerateTestRes{}
	data, callErr := askai.GenerateTest(ctx, req.SupplierName, req.ModelId, req.Prompt)
	if callErr != nil {
		res.SetError(callErr)
		return res, nil
	}
	res.Data = data
	res.SetSuccess("文本生成测试完成；没有发送邮件或进行网页研究")
	return res, nil
}
