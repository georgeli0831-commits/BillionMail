package v1

import "github.com/gogf/gf/v2/frame/g"

// The controller checks the browser session before strictly decoding the body.
type MailABStatusReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_ab_status" method:"post" tags:"邮件营销" summary:"查看 A/B 投递回执"`
}

type MailABPrepareReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_ab_prepare" method:"post" tags:"邮件营销" summary:"登记一次性 A/B 测试"`
}

type MailABPreviewReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_ab_preview" method:"post" tags:"邮件营销" summary:"核对 A/B 版本与收件人"`
}

type MailABQueueReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_ab_queue" method:"post" tags:"邮件营销" summary:"确认 A/B 版本入队"`
}

type MailABProofReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_ab_proof" method:"post" tags:"邮件营销" summary:"核实首封邮件的原始邮件头"`
}

type MailABCloseReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_ab_close" method:"post" tags:"邮件营销" summary:"确认结束本次五址投递测试"`
}
