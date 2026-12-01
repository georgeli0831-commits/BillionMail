package v1

import "github.com/gogf/gf/v2/frame/g"

type BatchesListReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/list" method:"post" tags:"客户开发" summary:"日期与来源批次"`
}
type CustomsDefaultReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/imports/default_strategy" method:"post" tags:"客户开发" summary:"明确创建默认海关候选策略"`
}

type BatchCompaniesReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/companies" method:"post" tags:"客户开发" summary:"批次关联客户"`
}
