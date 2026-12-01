package v1

import "github.com/gogf/gf/v2/frame/g"

type LabelsListReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/labels/list" method:"post" tags:"客户开发" summary:"查询可复用业务分类"`
}
type LabelsSaveReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/labels/save" method:"post" tags:"客户开发" summary:"保存手动业务分类"`
}
type LabelsArchiveReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/labels/archive" method:"post" tags:"客户开发" summary:"移出可选业务分类"`
}
