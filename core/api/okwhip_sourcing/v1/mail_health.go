package v1

import "github.com/gogf/gf/v2/frame/g"

type MailHealthStatusReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_health_status" method:"post" tags:"邮件营销" summary:"核对邮件统计与暂停"`
}

type MailHealthMailboxReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_health_mailbox" method:"post" tags:"邮件营销" summary:"保存开发邮箱"`
}

type MailHealthCheckReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_health_check" method:"post" tags:"邮件营销" summary:"验证邮箱收发连接，不发信"`
}

type MailHealthSyncReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_health_sync" method:"post" tags:"邮件营销" summary:"按邮件头登记开发信回复"`
}

type MailHealthEventReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_health_event" method:"post" tags:"邮件营销" summary:"登记邮件反馈"`
}

type MailHealthResumeReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_health_resume" method:"post" tags:"邮件营销" summary:"恢复暂停的通道或邮箱"`
}

type MailOutreachPreviewReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_outreach_preview" method:"post" tags:"邮件营销" summary:"预览单封商务联系"`
}

type MailOutreachDispatchReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/batches/mail_outreach_dispatch" method:"post" tags:"邮件营销" summary:"确认已审核的单封商务联系"`
}
