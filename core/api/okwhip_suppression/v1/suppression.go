package v1

import (
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/utility/types/api_v1"

	"github.com/gogf/gf/v2/frame/g"
)

type ListReq struct {
	g.Meta `path:"/okwhip/v1/suppressions/list" method:"get" tags:"Okwhip suppression" summary:"搜索禁止联系名单"`
	Query  string `json:"q"`
	Limit  int    `json:"limit" d:"50"`
	Offset int    `json:"offset"`
}

type AddReq struct {
	g.Meta `path:"/okwhip/v1/suppressions/add" method:"post" tags:"Okwhip suppression" summary:"加入禁止联系名单"`
	suppression.Input
	IdempotencyKey string `json:"idempotency_key"`
}

type CheckReq struct {
	g.Meta    `path:"/okwhip/v1/suppressions/check" method:"post" tags:"Okwhip suppression" summary:"核对禁止联系规则"`
	Recipient string `json:"recipient"`
}

type RemoveReq struct {
	g.Meta         `path:"/okwhip/v1/suppressions/remove" method:"post" tags:"Okwhip suppression" summary:"业主确认移出禁止联系名单"`
	ID             int64  `json:"id"`
	Confirm        bool   `json:"confirm"`
	IdempotencyKey string `json:"idempotency_key"`
}

type ImportReq struct {
	g.Meta         `path:"/okwhip/v1/suppressions/import_d1" method:"post" tags:"Okwhip suppression" summary:"一次性导入 D1 JSON"`
	Entries        []suppression.D1Entry `json:"entries"`
	IdempotencyKey string                `json:"idempotency_key"`
}

type Response struct{ api_v1.StandardRes }
