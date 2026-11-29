package agenthttp

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"billionmail-core/internal/service/okwhip/whatsappconsole"
	"context"
	"encoding/json"
	"errors"
	"github.com/gogf/gf/v2/database/gdb"
)

func executeWhatsApp(ctx context.Context, db gdb.DB, principal authz.Principal, call agent.Call, action authz.Action, raw json.RawMessage) (any, bool, error) {
	return whatsappconsole.Execute(ctx, db, principal, action, raw, func(ctx context.Context, tx gdb.TX, result any) error {
		return agent.FinishTx(ctx, tx, call, "sha256:"+hash(result))
	})
}
func whatsappCode(err error) (string, bool) {
	switch {
	case errors.Is(err, whatsapp.ErrInvalid), errors.Is(err, whatsapp.ErrNotFound):
		return "INVALID_ARGUMENT", true
	case errors.Is(err, whatsapp.ErrConflict):
		return "CONFLICT", true
	case errors.Is(err, whatsapp.ErrForbidden):
		return "FORBIDDEN", true
	case errors.Is(err, whatsapp.ErrBlocked):
		return "CONTACT_BLOCKED", true
	case errors.Is(err, whatsapp.ErrDisabled), errors.Is(err, whatsapp.ErrUnavailable):
		return "UNAVAILABLE", true
	}
	return "", false
}

func whatsappTools() []Tool {
	items := []struct {
		action      authz.Action
		description string
		args        any
	}{
		{authz.WhatsAppMetadata, "读取人工工作区真实能力：尚未接通、不能发送、官方24小时窗口未知，无凭证。", whatsappconsole.EmptyArgs{}},
		{authz.WhatsAppIdentitiesList, "按公司、账户/用户参考、许可及禁联条件分页读取人工身份；不是同步收件箱。", whatsapp.ListInput{}},
		{authz.WhatsAppIdentitiesGet, "读取人工身份、公司侧卡及最近50条记录、服务草稿和待办；没有平台核验。", whatsappconsole.IDArgs{}},
		{authz.WhatsAppIdentitiesCreate, "关联已有公司创建独立人工参考身份，电话号码可空，许可始终未知；不继承邮箱许可。", whatsappconsole.CreateArgs{}},
		{authz.WhatsAppIdentitiesConsent, "仅登记明确退出，并保留实际来源与人工声明时间。不能登记同意或恢复许可。", whatsappconsole.ConsentArgs{}},
		{authz.WhatsAppIdentitiesBlock, "按版本单向加入本WhatsApp身份禁联，保留理由；不能解除。", whatsappconsole.BlockArgs{}},
		{authz.WhatsAppNotesAdd, "登记历史来信、去信或内部备注。全部为人工记录，不能证明平台实收或开启官方24小时窗口。", whatsappconsole.NoteArgs{}},
		{authz.WhatsAppDraftsSave, "准备或修改未发送的人工服务回复草稿（文本或HTTPS图片说明引用），不加载图片，不提供营销模板或发送。", whatsappconsole.DraftArgs{}},
		{authz.WhatsAppTasksSave, "按身份与待办双版本保存人工跟进待办，不联系客户。", whatsappconsole.TaskArgs{}},
		{authz.WhatsAppTasksComplete, "按身份与待办双版本标记人工待办完成。", whatsappconsole.CompleteArgs{}},
		{authz.WhatsAppTimelineList, "分页读取人工工作时间线，以created_at录入时间为主；occurred_at只是人工声明发生时间。", whatsappconsole.PageArgs{}},
		{authz.WhatsAppDraftsList, "分页读取本身份的未发送服务草稿，无发送或投递状态。", whatsappconsole.PageArgs{}},
		{authz.WhatsAppTasksList, "按状态分页读取人工跟进待办。", whatsappconsole.TasksArgs{}},
	}
	result := make([]Tool, 0, len(items))
	for _, item := range items {
		read := whatsappconsole.ReadOnly(item.action)
		result = append(result, Tool{Name: string(item.action), Description: item.description, InputSchema: whatsappconsole.ArgumentSchema(item.args), Annotations: map[string]any{"readOnlyHint": read, "destructiveHint": false, "idempotentHint": !read, "openWorldHint": false}})
	}
	return result
}
