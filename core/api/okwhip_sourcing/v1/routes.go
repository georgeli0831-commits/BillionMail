package v1

import (
	"billionmail-core/utility/types/api_v1"
	"github.com/gogf/gf/v2/frame/g"
)

// Bodies are decoded by the exact shared UI/MCP contract after authentication.
type StrategiesListReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/strategies/list" method:"post" tags:"客户开发" summary:"客户开发StrategiesList"`
}
type StrategiesGetReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/strategies/get" method:"post" tags:"客户开发" summary:"客户开发StrategiesGet"`
}
type StrategiesCreateReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/strategies/create" method:"post" tags:"客户开发" summary:"客户开发StrategiesCreate"`
}
type StrategiesUpdateReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/strategies/update" method:"post" tags:"客户开发" summary:"客户开发StrategiesUpdate"`
}
type CompaniesListReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/companies/list" method:"post" tags:"客户开发" summary:"客户开发CompaniesList"`
}
type CompaniesGetReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/companies/get" method:"post" tags:"客户开发" summary:"客户开发CompaniesGet"`
}
type CompaniesCreateReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/companies/create" method:"post" tags:"客户开发" summary:"客户开发CompaniesCreate"`
}
type CompaniesUpdateReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/companies/update" method:"post" tags:"客户开发" summary:"客户开发CompaniesUpdate"`
}
type CompaniesExcludeReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/companies/exclude" method:"post" tags:"客户开发" summary:"客户开发CompaniesExclude"`
}
type EvidenceAddReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/evidence/add" method:"post" tags:"客户开发" summary:"客户开发EvidenceAdd"`
}
type ContactsAddReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/contacts/add" method:"post" tags:"客户开发" summary:"客户开发ContactsAdd"`
}
type ImportPreviewReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/imports/preview" method:"post" tags:"客户开发" summary:"客户开发ImportPreview"`
}
type ImportCommitReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/imports/commit" method:"post" tags:"客户开发" summary:"客户开发ImportCommit"`
}
type CompaniesApproveReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/companies/approve" method:"post" tags:"客户开发" summary:"客户开发CompaniesApprove"`
}

type Response struct{ api_v1.StandardRes }
