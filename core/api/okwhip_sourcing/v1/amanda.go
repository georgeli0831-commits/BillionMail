package v1

import "github.com/gogf/gf/v2/frame/g"

type MailAmandaSelfTestReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_self_test" method:"post" tags:"邮件营销" summary:"负责人按本次获准的五址自测范围逐封验证"`
}
type MailAmandaLimitReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_limit" method:"post" tags:"邮件营销" summary:"负责人设置 Amanda 每日提交上限"`
}

type MailAmandaStatusReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_status" method:"post" tags:"邮件营销" summary:"核对 Amanda 商务回复额度和回执"`
}
type MailAmandaPreviewReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_preview" method:"post" tags:"邮件营销" summary:"预览客户已索取的商务资料"`
}
type MailAmandaDispatchReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_dispatch" method:"post" tags:"邮件营销" summary:"负责人确认后用 Amanda 提交本批中的一封"`
}
