package v1

import (
	"billionmail-core/utility/types/api_v1"
	"github.com/gogf/gf/v2/frame/g"
)

type StartReq struct {
	g.Meta `path:"/okwhip/v1/whatsapp/acquisition/start" method:"post" tags:"WhatsApp获客" summary:"AcquisitionStart"`
}
type GetReq struct {
	g.Meta `path:"/okwhip/v1/whatsapp/acquisition/get" method:"post" tags:"WhatsApp获客" summary:"AcquisitionGet"`
}
type ResultsReq struct {
	g.Meta `path:"/okwhip/v1/whatsapp/acquisition/results" method:"post" tags:"WhatsApp获客" summary:"AcquisitionResults"`
}
type TransferReq struct {
	g.Meta `path:"/okwhip/v1/whatsapp/acquisition/transfer" method:"post" tags:"WhatsApp获客" summary:"AcquisitionTransfer"`
}
type Response struct{ api_v1.StandardRes }
