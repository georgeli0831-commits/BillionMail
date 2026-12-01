package agenthttp

import (
	"billionmail-core/internal/service/email_template"
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"context"
	"encoding/json"
	"errors"

	"github.com/gogf/gf/v2/database/gdb"
)

func draftTools() []Tool {
	content := func() map[string]any {
		return map[string]any{"name": text(1, 160), "html": text(1, email_template.MCPDraftHTMLLimit)}
	}
	create := content()
	create["idempotency_key"] = map[string]any{"type": "string", "pattern": "^[A-Za-z0-9_-]{8,128}$", "minLength": 8, "maxLength": 128}
	update := content()
	update["template_id"] = integer(1, 2147483647)
	update["expected_version"] = integer(1, 2147483647)
	update["expected_hash"] = map[string]any{"type": "string", "pattern": "^[a-f0-9]{64}$", "minLength": 64, "maxLength": 64}
	write := map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}
	return []Tool{
		{Name: string(authz.EmailDraftCreate), Description: "创建本客户端的HTML邮件草稿，最大32KiB；相同幂等key不重复创建。不调用AI/搜索，不发送，不修改联系人或配置。", InputSchema: object(create, "name", "html", "idempotency_key"), Annotations: write},
		{Name: string(authz.EmailDraftGet), Description: "读取本客户端创建的一个草稿及版本/指纹；不能枚举或读取其他模板、账号或密钥。", InputSchema: object(map[string]any{"template_id": integer(1, 2147483647)}, "template_id"), Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "openWorldHint": false}},
		{Name: string(authz.EmailDraftUpdate), Description: "按上次读取的version和revision_hash条件更新本客户端草稿；冲突或已分配发送任务时拒绝。不会发送或调用外部服务。", InputSchema: object(update, "template_id", "expected_version", "expected_hash", "name", "html"), Annotations: write},
	}
}

func executeDraft(ctx context.Context, db gdb.DB, p authz.Principal, call agent.Call, action authz.Action, raw json.RawMessage) (any, bool, error) {
	if !authz.IsDraftAction(action) || authz.Authorize(ctx, db, p, action) != nil {
		return nil, false, agent.ErrForbidden
	}
	store := email_template.MCPDraftStore{DB: db}
	after := func(ctx context.Context, tx gdb.TX, result email_template.MCPDraft) error {
		if authz.Authorize(ctx, db, p, action) != nil {
			return agent.ErrForbidden
		}
		return agent.FinishTx(ctx, tx, call, "sha256:"+result.RevisionHash)
	}
	switch action {
	case authz.EmailDraftCreate:
		var args email_template.MCPDraftInput
		if strict(raw, &args) != nil {
			return nil, false, agent.ErrInvalid
		}
		result, err := store.Create(ctx, p.ClientID, args, after)
		return result, true, draftError(err)
	case authz.EmailDraftGet:
		var args struct {
			TemplateID int `json:"template_id"`
		}
		if strict(raw, &args) != nil {
			return nil, false, agent.ErrInvalid
		}
		result, err := store.Get(ctx, p.ClientID, args.TemplateID)
		return result, false, draftError(err)
	case authz.EmailDraftUpdate:
		var args email_template.MCPDraftUpdate
		if strict(raw, &args) != nil {
			return nil, false, agent.ErrInvalid
		}
		result, err := store.Update(ctx, p.ClientID, args, after)
		return result, true, draftError(err)
	}
	return nil, false, agent.ErrForbidden
}

func draftError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, email_template.ErrDraftMissing):
		return agent.ErrForbidden
	case errors.Is(err, email_template.ErrDraftInvalid):
		return agent.ErrInvalid
	case errors.Is(err, email_template.ErrDraftConflict):
		return agent.ErrConflict
	}
	return err
}
