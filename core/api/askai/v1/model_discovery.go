package v1

import (
	"billionmail-core/utility/types/api_v1"
	"github.com/gogf/gf/v2/frame/g"
)

type DiscoverModelsReq struct {
	g.Meta       `path:"/askai/supplier/discover_models" method:"post" tags:"AskAi" summary:"Discover account text models using the saved supplier credential"`
	SupplierName string `json:"supplierName" v:"required#supplier name is required"`
}

type DiscoverModelsRes struct{ api_v1.StandardRes }
