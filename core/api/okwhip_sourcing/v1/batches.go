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

type BatchMailPreviewReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_preview" method:"post" tags:"客户开发" summary:"预检已选批次客户的邮件历史"`
}
type BatchMailManualPreviewReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_manual_preview" method:"post" tags:"客户开发" summary:"预检手动输入的收件人"`
}
type BatchMailManualSubmitReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_manual_submit" method:"post" tags:"客户开发" summary:"提交手动输入的收件人审核"`
}
type BatchMailReviewSubmitReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_review_submit" method:"post" tags:"客户开发" summary:"提交群发名单审核"`
}
type BatchMailReviewListReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_review_list" method:"post" tags:"客户开发" summary:"查看已提交的批次群发审核"`
}
type BatchMailReviewGetReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_review_get" method:"post" tags:"客户开发" summary:"读取已提交的群发名单快照"`
}
type BatchMailConsentGetReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_consent_get" method:"post" tags:"客户开发" summary:"读取邮件订阅许可"`
}
type BatchMailConsentRecordReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_consent_record" method:"post" tags:"客户开发" summary:"登记明确邮件订阅许可"`
}
type BatchMailConsentRevokeReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_consent_revoke" method:"post" tags:"客户开发" summary:"登记邮件订阅许可撤回"`
}
type BatchMailCampaignPreviewReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_campaign_preview" method:"post" tags:"客户开发" summary:"核对群发确认内容"`
}
type BatchMailCampaignQueueReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_campaign_queue" method:"post" tags:"客户开发" summary:"确认群发并入队"`
}
