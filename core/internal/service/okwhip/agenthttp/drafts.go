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
	update["draft_id"] = integer(1, 2147483647)
	update["expected_version"] = integer(1, 2147483647)
	update["expected_hash"] = map[string]any{"type": "string", "pattern": "^[a-f0-9]{64}$", "minLength": 64, "maxLength": 64}
	update["idempotency_key"] = create["idempotency_key"]
	write := map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}
	return []Tool{
		{Name: string(authz.EmailDraftCreate), Description: "创建本客户端的HTML邮件草稿，最大32KiB；相同幂等key不重复创建。不调用AI/搜索，不发送，不修改联系人或配置。", InputSchema: object(create, "name", "html", "idempotency_key"), Annotations: write},
		{Name: string(authz.EmailDraftGet), Description: "按稳定draft_id读取本客户端草稿、当前template_id及版本/指纹；不接受任意原生模板ID，不枚举或读取其他账号/密钥。", InputSchema: object(map[string]any{"draft_id": integer(1, 2147483647)}, "draft_id"), Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "openWorldHint": false}},
		{Name: string(authz.EmailDraftUpdate), Description: "按稳定draft_id、version和revision_hash生成独立模板版本。需幂等key；旧模板绝不修改，已关联营销任务内容保持固定。不会发送或调用外部服务。", InputSchema: object(update, "draft_id", "expected_version", "expected_hash", "name", "html", "idempotency_key"), Annotations: write},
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
			DraftID int `json:"draft_id"`
		}
		if strict(raw, &args) != nil {
			return nil, false, agent.ErrInvalid
		}
		result, err := store.Get(ctx, p.ClientID, args.DraftID)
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
