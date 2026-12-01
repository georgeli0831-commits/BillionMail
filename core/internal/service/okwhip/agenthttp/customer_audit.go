package agenthttp

// Okwhip modification, 2026-12-01: customer audit MCP tools. Read-only and
// separate from the remote read-only list and the draft tools; see
// docs/okwhip/MCP-CUSTOMER-AUDIT.md.

import (
	"context"
	"encoding/json"
	"errors"

	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/customeraudit"

	"github.com/gogf/gf/v2/database/gdb"
)

func customerAuditTools() []Tool {
	read := map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}
	enum := func(values ...string) map[string]any { return map[string]any{"type": "string", "enum": values} }
	findings := map[string]any{
		"run_id": integer(1, 9007199254740991),
		"class":  enum("exact", "conflict", "review", "quality"),
		"status": enum("open", "archived", "linked", "dismissed", "stale"),
		"kind":   enum(customeraudit.AllKinds...),
		"page":   integer(1, 10000),
		"size":   integer(1, 50),
	}
	return []Tool{
		{Name: string(authz.CustomerAuditOverview), Description: "读取客户数据审查概况：各类数据总量、已逻辑归档数量和最近10次审查。只读，不创建审查、不清理、不调用AI。", InputSchema: object(map[string]any{}), Annotations: read},
		{Name: string(authz.CustomerAuditRuns), Description: "列出最近的客户数据审查（最多50次）及进度、快照、AI预算。只读。", InputSchema: object(map[string]any{"limit": integer(1, 50)}), Annotations: read},
		{Name: string(authz.CustomerAuditRunGet), Description: "按run_id读取一次客户数据审查的状态、快照、计数和漂移说明。只读。", InputSchema: object(map[string]any{"run_id": integer(1, 9007199254740991)}, "run_id"), Annotations: read},
		{Name: string(authz.CustomerAuditFindings), Description: "分页读取一次审查的重复、冲突、待审和数据质量发现及成员摘要、导入来源、已存AI建议。只读：归档、关联、忽略、自动清理、撤销和AI建议只能由业主在后台操作。", InputSchema: object(findings, "run_id"), Annotations: read},
	}
}

// auditOverview drops the saved-model list: it is an owner UI choice and the
// MCP contract does not expose AI configuration.
type auditOverview struct {
	PolicyVersion string                    `json:"policy_version"`
	Kinds         []customeraudit.KindCount `json:"kinds"`
	Runs          []customeraudit.Run       `json:"runs"`
	ScopeNote     string                    `json:"scope_note"`
}

type auditFindings struct {
	Items []customeraudit.Finding `json:"items"`
	Total int                     `json:"total"`
	Page  int                     `json:"page"`
	Size  int                     `json:"size"`
}

var customerAuditStore = func(db gdb.DB) *customeraudit.Store { return customeraudit.NewStore(db) }

func executeCustomerAudit(ctx context.Context, db gdb.DB, p authz.Principal, action authz.Action, raw json.RawMessage) (any, bool, error) {
	if !authz.IsCustomerAuditAction(action) || authz.IsCustomerAuditExecAction(action) || authz.Authorize(ctx, db, p, action) != nil || !authz.CustomerAuditIssuerIsAdmin(ctx, db, p) {
		return nil, false, agent.ErrForbidden
	}
	store := customerAuditStore(db)
	switch action {
	case authz.CustomerAuditOverview:
		var args struct{}
		if strict(raw, &args) != nil {
			return nil, false, agent.ErrInvalid
		}
		o, err := store.Overview(ctx)
		if err != nil {
			return nil, false, auditError(err)
		}
		return auditOverview{PolicyVersion: o.PolicyVersion, Kinds: o.Kinds, Runs: o.Runs, ScopeNote: o.ScopeNote}, false, nil
	case authz.CustomerAuditRuns:
		var args struct {
			Limit int `json:"limit"`
		}
		if strict(raw, &args) != nil || args.Limit < 0 || args.Limit > 50 {
			return nil, false, agent.ErrInvalid
		}
		runs, err := store.Runs(ctx, args.Limit)
		return map[string]any{"runs": runs}, false, auditError(err)
	case authz.CustomerAuditRunGet:
		var args struct {
			RunID int64 `json:"run_id"`
		}
		if strict(raw, &args) != nil || args.RunID <= 0 {
			return nil, false, agent.ErrInvalid
		}
		run, err := store.GetRun(ctx, args.RunID)
		return run, false, auditError(err)
	case authz.CustomerAuditFindings:
		var args struct {
			RunID  int64  `json:"run_id"`
			Class  string `json:"class"`
			Status string `json:"status"`
			Kind   string `json:"kind"`
			Page   int    `json:"page"`
			Size   int    `json:"size"`
		}
		if strict(raw, &args) != nil || args.RunID <= 0 || args.Page < 0 || args.Page > 10000 || args.Size < 0 || args.Size > 50 {
			return nil, false, agent.ErrInvalid
		}
		if args.Page == 0 {
			args.Page = 1
		}
		if args.Size == 0 {
			args.Size = 20
		}
		items, total, err := store.Findings(ctx, customeraudit.FindingQuery{RunID: args.RunID, Class: args.Class, Status: args.Status, Kind: args.Kind, Page: args.Page, Size: args.Size})
		if err != nil {
			return nil, false, auditError(err)
		}
		return auditFindings{Items: items, Total: total, Page: args.Page, Size: args.Size}, false, nil
	}
	return nil, false, agent.ErrForbidden
}

func auditError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, customeraudit.ErrInvalid):
		return agent.ErrInvalid
	case errors.Is(err, customeraudit.ErrNotFound):
		return agent.ErrForbidden
	}
	return err
}
