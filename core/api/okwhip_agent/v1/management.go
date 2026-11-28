package v1

import (
	"billionmail-core/utility/types/api_v1"
	"github.com/gogf/gf/v2/frame/g"
)

type ListReq struct {
	g.Meta `path:"/okwhip/v1/mcp/clients" method:"get" tags:"MCP management" summary:"业主查看 MCP 客户端"`
}
type IssueReq struct {
	g.Meta `path:"/okwhip/v1/mcp/issue" method:"post" tags:"MCP management" summary:"业主签发 MCP 密钥"`
}
type RevokeReq struct {
	g.Meta `path:"/okwhip/v1/mcp/revoke" method:"post" tags:"MCP management" summary:"业主撤销 MCP 密钥"`
}
type Response struct{ api_v1.StandardRes }
