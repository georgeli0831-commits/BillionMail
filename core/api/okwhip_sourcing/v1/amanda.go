package v1

import "github.com/gogf/gf/v2/frame/g"

type MailAmandaInboxReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_inbox" method:"post" tags:"邮件回复" summary:"负责人读取同步状态及标记会话已读"`
}
type MailAmandaPreferencesReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_preferences" method:"post" tags:"邮件回复" summary:"负责人管理回复模式和预设"`
}
type MailAmandaAIDraftReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_ai_draft" method:"post" tags:"邮件营销" summary:"负责人按选定场景生成通用草稿，不传客户信息"`
}
type MailAmandaComposeDraftReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_compose_draft" method:"post" tags:"邮件营销" summary:"负责人读取或保存撰写中的邮件草稿"`
}
type MailAmandaSendIndexReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_send_index" method:"post" tags:"邮件营销" summary:"负责人读取已发邮件去重索引"`
}
type MailAmandaGroupsReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_groups" method:"post" tags:"邮件营销" summary:"负责人管理客户分组及成员"`
}
type MailAmandaThreadsReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_threads" method:"post" tags:"邮件回复" summary:"负责人查看会话或手动同步匹配来信"`
}
type MailAmandaReplyPreviewReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_reply_preview" method:"post" tags:"邮件回复" summary:"核对当前会话回复"`
}
type MailAmandaReplyDispatchReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_reply_dispatch" method:"post" tags:"邮件回复" summary:"负责人确认回复一封"`
}

type MailAmandaDomainCheckReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_domain_check" method:"post" tags:"邮件营销" summary:"负责人检查所选邮箱的域名收信能力"`
}

type MailAmandaEngagementReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_engagement" method:"post" tags:"邮件营销" summary:"负责人查看 Amanda 邮件打开、点击与回复"`
}

type MailAmandaSelfTestReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_self_test" method:"post" tags:"邮件营销" summary:"负责人按本次获准的五址自测范围逐封验证"`
}
type MailAmandaLimitReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_limit" method:"post" tags:"邮件营销" summary:"负责人设置 Amanda 每日上限、发送间隔或确认解除批量暂停"`
}

type MailAmandaStatusReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_status" method:"post" tags:"邮件营销" summary:"核对 Amanda 直发额度和回执"`
}
type MailAmandaPreviewReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_preview" method:"post" tags:"邮件营销" summary:"负责人按名单审核 Amanda 批量直发"`
}
type MailAmandaScheduleReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_schedule" method:"post" tags:"邮件营销" summary:"负责人确认定时发送或查看、取消定时邮件"`
}
type MailAmandaDispatchReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_dispatch" method:"post" tags:"邮件营销" summary:"负责人确认后用 Amanda 提交本批中的一封"`
}

type MailAmandaFollowupReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_amanda_followup" method:"post" tags:"邮件回复" summary:"负责人登记或结束原信补件提醒"`
}
