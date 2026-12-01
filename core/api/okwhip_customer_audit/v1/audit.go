// Okwhip modification, 2026-12-01: AI customer data audit (customeraudit).
// Admin only; no endpoint sends mail, runs SQL from a model or deletes rows.
package v1

import (
	"billionmail-core/internal/service/okwhip/customeraudit"
	"billionmail-core/utility/types/api_v1"

	"github.com/gogf/gf/v2/frame/g"
)

type OverviewReq struct {
	g.Meta `path:"/okwhip/customer-audit/overview" method:"get" tags:"客户数据审查" summary:"Scope sizes, recent runs, saved models"`
}
type OverviewRes struct {
	api_v1.StandardRes
	Data customeraudit.Overview `json:"data"`
}

type RunCreateReq struct {
	g.Meta `path:"/okwhip/customer-audit/runs/create" method:"post" tags:"客户数据审查" summary:"Create an audit run over a frozen snapshot"`
	// Slices are bounded in the service; GF's max-length would measure the
	// serialized string and reject valid lists such as ["company"].
	Kinds         []string `json:"kinds"`
	StrategyID    int64    `json:"strategy_id"`
	ImportBatchID int64    `json:"import_batch_id"`
	CompanyStatus string   `json:"company_status" v:"max-length:16"`
	GroupID       int64    `json:"group_id"`
	CreatedFrom   int64    `json:"created_from"`
	CreatedTo     int64    `json:"created_to"`
	// D4 recorded-field conditions, validated exactly like a strategy's.
	Countries         []string `json:"countries"`
	States            []string `json:"states"`
	CompanyTypes      []string `json:"company_types"`
	CompanyTypeLabels []string `json:"company_type_labels"`
	Industries        []string `json:"industries"`
	SizeBands         []string `json:"size_bands"`
	Products          []string `json:"products"`
	HSCodes           []string `json:"hs_codes"`
	IdempotencyKey    string   `json:"idempotency_key" v:"required|max-length:80"`
}
type RunRes struct {
	api_v1.StandardRes
	Data customeraudit.Run `json:"data"`
}

type RunStepReq struct {
	g.Meta `path:"/okwhip/customer-audit/runs/step" method:"post" tags:"客户数据审查" summary:"Advance one cursor batch"`
	RunID  int64 `json:"run_id" v:"required|min:1"`
}

type RunCancelReq struct {
	g.Meta `path:"/okwhip/customer-audit/runs/cancel" method:"post" tags:"客户数据审查" summary:"Cancel a scanning run"`
	RunID  int64 `json:"run_id" v:"required|min:1"`
}

type RunGetReq struct {
	g.Meta `path:"/okwhip/customer-audit/runs/get" method:"get" tags:"客户数据审查" summary:"One run with real counters"`
	RunID  int64 `json:"run_id" v:"required|min:1"`
}

type FindingsReq struct {
	g.Meta `path:"/okwhip/customer-audit/findings" method:"get" tags:"客户数据审查" summary:"Findings of a run"`
	RunID  int64  `json:"run_id" v:"required|min:1"`
	Class  string `json:"class" v:"max-length:16"`
	Status string `json:"status" v:"max-length:16"`
	Kind   string `json:"kind" v:"max-length:32"`
	Page   int    `json:"page"`
	Size   int    `json:"size"`
}
type FindingsRes struct {
	api_v1.StandardRes
	Data struct {
		List  []customeraudit.Finding `json:"list"`
		Total int                     `json:"total"`
	} `json:"data"`
}

type DecideReq struct {
	g.Meta         `path:"/okwhip/customer-audit/findings/decide" method:"post" tags:"客户数据审查" summary:"Archive, link or dismiss one finding"`
	FindingID      int64   `json:"finding_id" v:"required|min:1"`
	FindingVersion int     `json:"finding_version" v:"required|min:1"`
	Decision       string  `json:"decision" v:"required|in:archive,link,dismiss"`
	CanonicalID    int64   `json:"canonical_id"`
	ArchiveIDs     []int64 `json:"archive_ids"` // at most 50, checked by the service
	IdempotencyKey string  `json:"idempotency_key" v:"required|max-length:80"`
}
type ActionRes struct {
	api_v1.StandardRes
	Data customeraudit.ActionResult `json:"data"`
}

type SuggestReq struct {
	g.Meta     `path:"/okwhip/customer-audit/findings/ai" method:"post" tags:"客户数据审查" summary:"Ask a saved model for suggestions (no auto retry)"`
	RunID      int64   `json:"run_id" v:"required|min:1"`
	Supplier   string  `json:"supplier" v:"required|max-length:64"`
	Model      string  `json:"model" v:"required|max-length:200"`
	Limit      int     `json:"limit"`
	FindingIDs []int64 `json:"finding_ids"` // at most 10, checked by the service
}
type SuggestRes struct {
	api_v1.StandardRes
	Data customeraudit.AIResult `json:"data"`
}

type AutoCleanReq struct {
	g.Meta `path:"/okwhip/customer-audit/runs/auto-clean" method:"post" tags:"客户数据审查" summary:"Archive exact copies of a completed run"`
	RunID  int64 `json:"run_id" v:"required|min:1"`
	Limit  int   `json:"limit"`
}
type AutoCleanRes struct {
	api_v1.StandardRes
	Data customeraudit.AutoCleanResult `json:"data"`
}

type UndoReq struct {
	g.Meta         `path:"/okwhip/customer-audit/actions/undo" method:"post" tags:"客户数据审查" summary:"Undo one archive/link/dismiss"`
	ActionID       int64  `json:"action_id" v:"required|min:1"`
	IdempotencyKey string `json:"idempotency_key" v:"required|max-length:80"`
}

type AIBudgetReq struct {
	g.Meta `path:"/okwhip/customer-audit/runs/ai-budget" method:"post" tags:"客户数据审查" summary:"Set a run's whole AI budget and resume a pause"`
	RunID  int64 `json:"run_id" v:"required|min:1"`
	Calls  int64 `json:"calls" v:"min:0|max:1000"`
	Tokens int64 `json:"tokens" v:"min:0|max:5000000"`
}
type AIBudgetRes struct {
	api_v1.StandardRes
	Data customeraudit.AIBudget `json:"data"`
}
