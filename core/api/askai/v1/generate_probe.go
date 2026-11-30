package v1

import (
	"billionmail-core/utility/types/api_v1"
	"github.com/gogf/gf/v2/frame/g"
)

type GenerateTestReq struct {
	g.Meta       `path:"/askai/supplier/generate_test" method:"post" tags:"AskAi" summary:"Explicit single text generation test; does not send email"`
	SupplierName string `json:"supplierName" v:"required"`
	ModelId      string `json:"modelId" v:"required"`
	Prompt       string `json:"prompt"`
}

type GenerateTestRes struct{ api_v1.StandardRes }
