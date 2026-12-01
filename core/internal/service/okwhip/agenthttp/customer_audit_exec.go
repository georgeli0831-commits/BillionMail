package agenthttp

// Okwhip modification, 2026-12-01: customer audit MCP execution (Spec D5).
// Each operation is its own scope. A token acts only inside runs it created
// itself, as the owner who issued it, with hard limits that MCP cannot
// change. AI suggestions are stored only; no decision is ever made by the
// model. See docs/okwhip/MCP-CUSTOMER-AUDIT.md.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/customeraudit"
	"billionmail-core/internal/service/okwhip/sourcingsearch"

	"github.com/gogf/gf/v2/database/gdb"
)

// MCPMaxExecCalls caps the execution calls one token may make (started or
// succeeded), whatever the tool.
const MCPMaxExecCalls = 200

var auditKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,48}$`)

func customerAuditExecTools() []Tool {
	write := func(idempotent, destructive bool) map[string]any {
		return map[string]any{"readOnlyHint": false, "destructiveHint": destructive, "idempotentHint": idempotent, "openWorldHint": false}
	}
	id := integer(1, 9007199254740991)
	key := map[string]any{"type": "string", "pattern": "^[A-Za-z0-9_-]{8,48}$", "minLength": 8, "maxLength": 48}
	list := func() map[string]any {
		return map[string]any{"type": "array", "maxItems": 20, "items": text(1, 100)}
	}
	kinds := map[string]any{"type": "array", "minItems": 1, "maxItems": len(customeraudit.AllKinds), "uniqueItems": true,
		"items": map[string]any{"type": "string", "enum": customeraudit.AllKinds}}
	create := map[string]any{"kinds": kinds, "strategy_id": id, "import_batch_id": id,
		"company_status": map[string]any{"type": "string", "enum": []string{"candidate", "review", "excluded", "approved"}},
		"group_id":       id, "created_from": integer(0, 2147483647), "created_to": integer(0, 2147483647),
		"countries": list(), "states": list(), "company_types": list(), "company_type_labels": list(), "industries": list(),
		"size_bands": list(), "products": list(), "hs_codes": list(), "idempotency_key": key}
	ids := map[string]any{"type": "array", "maxItems": 10, "uniqueItems": true, "items": id}
	return []Tool{
		{Name: string(authz.CustomerAuditRunCreate), Description: fmt.Sprintf("创建一次有限范围的客户数据审查（必须带至少一个筛选条件，不能全量；每个令牌最多%d次、每次最多冻结%d条）。只冻结快照，不改资料。需幂等key。", customeraudit.MCPMaxRunsPerToken, customeraudit.MCPMaxRunRows), InputSchema: object(create, "kinds", "idempotency_key"), Annotations: write(true, false)},
		{Name: string(authz.CustomerAuditRunStep), Description: "推进本令牌创建的一次审查扫描一步（有界批量），返回进度。只写审查表。", InputSchema: object(map[string]any{"run_id": id}, "run_id"), Annotations: write(true, false)},
		{Name: string(authz.CustomerAuditRunCancel), Description: "取消本令牌创建、仍在扫描的审查。", InputSchema: object(map[string]any{"run_id": id}, "run_id"), Annotations: write(true, false)},
		{Name: string(authz.CustomerAuditAISuggest), Description: fmt.Sprintf("对本令牌审查里的冲突/待审发现请求AI建议（每次最多10条，整轮硬预算%d次调用/%d token，MCP不能提高）。只保存建议，AI不做决定、不改资料，失败不自动重试。", customeraudit.MCPAIBudgetCalls, customeraudit.MCPAIBudgetTokens), InputSchema: object(map[string]any{"run_id": id, "supplier": text(1, 64), "model": text(1, 128), "limit": integer(1, 10), "finding_ids": ids}, "run_id", "supplier", "model"), Annotations: write(false, false)},
		{Name: string(authz.CustomerAuditDecide), Description: "对本令牌审查里的一条发现做人工决定：archive（逻辑归档，可撤销）、link（标记同一实体）或 dismiss。按版本校验，规则不满足则拒绝。需幂等key。", InputSchema: object(map[string]any{"finding_id": id, "finding_version": integer(1, 2147483647),
			"decision": map[string]any{"type": "string", "enum": []string{"archive", "link", "dismiss"}}, "canonical_id": id,
			"archive_ids": map[string]any{"type": "array", "maxItems": 50, "uniqueItems": true, "items": id}, "idempotency_key": key}, "finding_id", "finding_version", "decision", "idempotency_key"), Annotations: write(true, true)},
		{Name: string(authz.CustomerAuditAutoClean), Description: "对本令牌已完成的审查，按规则逻辑归档确定重复（每次最多50组，可逐条撤销）。不删除、不改原记录。", InputSchema: object(map[string]any{"run_id": id, "limit": integer(1, 50)}, "run_id"), Annotations: write(true, true)},
		{Name: string(authz.CustomerAuditUndo), Description: "撤销本令牌审查里的一次归档或关联，恢复可见；之后的修改保留。需幂等key。", InputSchema: object(map[string]any{"action_id": id, "idempotency_key": key}, "action_id", "idempotency_key"), Annotations: write(true, false)},
	}
}

// auditKey scopes a client key to its token, so MCP keys never collide with
// the owner console's keys or another token's.
func auditKey(tokenID int64, key string) (string, error) {
	if !auditKeyPattern.MatchString(key) {
		return "", agent.ErrInvalid
	}
	// A fixed-length digest: 4 + 40 characters whatever the token ID or the
	// client key length, inside the store's 16–80 key contract.
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s", tokenID, key)))
	return "mcp-" + hex.EncodeToString(sum[:20]), nil
}

func executeCustomerAuditExec(ctx context.Context, db gdb.DB, p authz.Principal, call agent.Call, action authz.Action, raw json.RawMessage) (any, bool, error) {
	if !authz.IsCustomerAuditExecAction(action) || authz.Authorize(ctx, db, p, action) != nil {
		return nil, false, agent.ErrForbidden
	}
	actor, ok := authz.CustomerAuditIssuer(ctx, db, p)
	if !ok {
		return nil, false, agent.ErrForbidden
	}
	tools := []string{}
	for _, a := range authz.CustomerAuditExecActions() {
		tools = append(tools, string(a))
	}
	used, err := db.GetValue(ctx, `SELECT count(*) FROM okwhip_agent_calls WHERE token_id=? AND id<>? AND tool IN(?) AND status IN('started','success')`, p.TokenID, call.ID, tools)
	if err != nil {
		return nil, false, err
	}
	if used.Int() >= MCPMaxExecCalls {
		return nil, false, agent.ErrRateLimited
	}
	origin := customeraudit.Origin{ClientID: p.ClientID, TokenID: p.TokenID}
	store := customerAuditStore(db)
	store.ActorCheck = customeraudit.TokenActorCheck(origin)
	own := func(run customeraudit.Run, err error) error {
		if err != nil {
			return auditExecError(err)
		}
		if run.OriginToken != p.TokenID || run.OriginClient != p.ClientID {
			return agent.ErrForbidden
		}
		return nil
	}
	var result any
	switch action {
	case authz.CustomerAuditRunCreate:
		var args struct {
			Kinds             []string `json:"kinds"`
			StrategyID        int64    `json:"strategy_id"`
			ImportBatchID     int64    `json:"import_batch_id"`
			CompanyStatus     string   `json:"company_status"`
			GroupID           int64    `json:"group_id"`
			CreatedFrom       int64    `json:"created_from"`
			CreatedTo         int64    `json:"created_to"`
			Countries         []string `json:"countries"`
			States            []string `json:"states"`
			CompanyTypes      []string `json:"company_types"`
			CompanyTypeLabels []string `json:"company_type_labels"`
			Industries        []string `json:"industries"`
			SizeBands         []string `json:"size_bands"`
			Products          []string `json:"products"`
			HSCodes           []string `json:"hs_codes"`
			IdempotencyKey    string   `json:"idempotency_key"`
		}
		if strict(raw, &args) != nil {
			return nil, false, agent.ErrInvalid
		}
		key, err := auditKey(p.TokenID, args.IdempotencyKey)
		if err != nil {
			return nil, false, err
		}
		scope := customeraudit.Scope{Kinds: args.Kinds, StrategyID: args.StrategyID, ImportBatchID: args.ImportBatchID, CompanyStatus: args.CompanyStatus,
			GroupID: args.GroupID, CreatedFrom: args.CreatedFrom, CreatedTo: args.CreatedTo,
			Recorded: &sourcingsearch.RecordedFilters{Countries: args.Countries, States: args.States, CompanyTypes: args.CompanyTypes, CompanyTypeLabels: args.CompanyTypeLabels,
				Industries: args.Industries, SizeBands: args.SizeBands, Products: args.Products, HSCodes: args.HSCodes}}
		result, err = store.CreateRunFor(ctx, actor, scope, key, origin)
		if err != nil {
			return nil, false, auditExecError(err)
		}
	case authz.CustomerAuditRunStep, authz.CustomerAuditRunCancel:
		var args struct {
			RunID int64 `json:"run_id"`
		}
		if strict(raw, &args) != nil || args.RunID <= 0 {
			return nil, false, agent.ErrInvalid
		}
		if err := own(store.GetRun(ctx, args.RunID)); err != nil {
			return nil, false, err
		}
		if action == authz.CustomerAuditRunStep {
			result, err = store.Step(ctx, actor, args.RunID)
		} else {
			result, err = store.Cancel(ctx, actor, args.RunID)
		}
		if err != nil {
			return nil, false, auditExecError(err)
		}
	case authz.CustomerAuditAISuggest:
		var args customeraudit.AIRequest
		if strict(raw, &args) != nil || args.RunID <= 0 || args.Limit < 0 || args.Limit > 10 || len(args.FindingIDs) > 10 {
			return nil, false, agent.ErrInvalid
		}
		if err := own(store.GetRun(ctx, args.RunID)); err != nil {
			return nil, false, err
		}
		result, err = store.Suggest(ctx, actor, args)
		if err != nil {
			return nil, false, auditExecError(err)
		}
	case authz.CustomerAuditDecide:
		var args customeraudit.Decision
		if strict(raw, &args) != nil || args.FindingID <= 0 || len(args.ArchiveIDs) > 50 {
			return nil, false, agent.ErrInvalid
		}
		if args.IdempotencyKey, err = auditKey(p.TokenID, args.IdempotencyKey); err != nil {
			return nil, false, err
		}
		if err := own(store.RunOfFinding(ctx, args.FindingID)); err != nil {
			return nil, false, err
		}
		result, err = store.Decide(ctx, actor, args)
		if err != nil {
			return nil, false, auditExecError(err)
		}
	case authz.CustomerAuditAutoClean:
		var args struct {
			RunID int64 `json:"run_id"`
			Limit int   `json:"limit"`
		}
		if strict(raw, &args) != nil || args.RunID <= 0 || args.Limit < 0 || args.Limit > 50 {
			return nil, false, agent.ErrInvalid
		}
		if args.Limit == 0 {
			args.Limit = 50
		}
		if err := own(store.GetRun(ctx, args.RunID)); err != nil {
			return nil, false, err
		}
		result, err = store.AutoClean(ctx, actor, args.RunID, args.Limit)
		if err != nil {
			return nil, false, auditExecError(err)
		}
	case authz.CustomerAuditUndo:
		var args struct {
			ActionID       int64  `json:"action_id"`
			IdempotencyKey string `json:"idempotency_key"`
		}
		if strict(raw, &args) != nil || args.ActionID <= 0 {
			return nil, false, agent.ErrInvalid
		}
		key, err := auditKey(p.TokenID, args.IdempotencyKey)
		if err != nil {
			return nil, false, err
		}
		if err := own(store.RunOfAction(ctx, args.ActionID)); err != nil {
			return nil, false, err
		}
		result, err = store.Undo(ctx, actor, args.ActionID, key)
		if err != nil {
			return nil, false, auditExecError(err)
		}
	default:
		return nil, false, agent.ErrForbidden
	}
	return result, false, nil
}

func auditExecError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, customeraudit.ErrInvalid):
		return agent.ErrInvalid
	case errors.Is(err, customeraudit.ErrNotFound), errors.Is(err, customeraudit.ErrActor):
		return agent.ErrForbidden
	case errors.Is(err, customeraudit.ErrLimit), errors.Is(err, customeraudit.ErrBudget):
		return agent.ErrRateLimited
	case errors.Is(err, customeraudit.ErrModel):
		return agent.ErrUnavailable
	case errors.Is(err, customeraudit.ErrBusy), errors.Is(err, customeraudit.ErrIdempotency), errors.Is(err, customeraudit.ErrStale),
		errors.Is(err, customeraudit.ErrPolicy), errors.Is(err, customeraudit.ErrRefused):
		return agent.ErrConflict
	}
	var refused *customeraudit.RefusedError
	if errors.As(err, &refused) {
		return agent.ErrConflict
	}
	return err
}
