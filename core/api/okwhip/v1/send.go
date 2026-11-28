// Okwhip modification, 2026-11-28: opt-in per-recipient send contract.
package v1

import (
	"billionmail-core/internal/service/okwhip"
	"billionmail-core/utility/types/api_v1"
	"github.com/gogf/gf/v2/frame/g"
)

type SendManyReq struct {
	g.Meta    `path:"/okwhip/v1/send_many" method:"post" tags:"Okwhip" summary:"Queue up to 100 individually personalized API messages"`
	APIKey    string        `json:"x-api-key" in:"header"`
	Addresser string        `json:"addresser"`
	Items     []okwhip.Item `json:"items"`
}

type SendManyRes struct{ api_v1.StandardRes }
