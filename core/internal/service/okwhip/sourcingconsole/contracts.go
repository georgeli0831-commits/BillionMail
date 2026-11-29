// Package sourcingconsole adapts trusted UI/MCP identities to one sourcing store.
package sourcingconsole

import "billionmail-core/internal/service/okwhip/sourcing"

type ListArgs struct {
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}
type GetArgs struct {
	ID      int64 `json:"id"`
	Version int   `json:"version"`
}
type StrategyCreateArgs struct {
	Name           string                  `json:"name"`
	Config         sourcing.StrategyConfig `json:"config"`
	IdempotencyKey string                  `json:"idempotency_key"`
}
type StrategyUpdateArgs struct {
	ID             int64                   `json:"id"`
	Version        int                     `json:"version"`
	Name           string                  `json:"name"`
	Config         sourcing.StrategyConfig `json:"config"`
	Status         string                  `json:"status"`
	IdempotencyKey string                  `json:"idempotency_key"`
}
type CompanyListArgs struct {
	StrategyID int64  `json:"strategy_id"`
	Status     string `json:"status"`
	Query      string `json:"query"`
	Limit      int    `json:"limit"`
	Offset     int    `json:"offset"`
}
type IDArgs struct {
	ID int64 `json:"id"`
}
type CompanyCreateArgs struct {
	StrategyID      int64                 `json:"strategy_id"`
	StrategyVersion int                   `json:"strategy_version"`
	Company         sourcing.CompanyInput `json:"company"`
	IdempotencyKey  string                `json:"idempotency_key"`
}
type CompanyUpdateArgs struct {
	ID             int64                 `json:"id"`
	Version        int                   `json:"version"`
	Company        sourcing.CompanyInput `json:"company"`
	IdempotencyKey string                `json:"idempotency_key"`
}
type ExcludeArgs struct {
	ID             int64  `json:"id"`
	Version        int    `json:"version"`
	Reason         string `json:"reason"`
	IdempotencyKey string `json:"idempotency_key"`
}
type EvidenceArgs struct {
	CompanyID      int64                  `json:"company_id"`
	Version        int                    `json:"version"`
	Evidence       sourcing.EvidenceInput `json:"evidence"`
	IdempotencyKey string                 `json:"idempotency_key"`
}
type ContactArgs struct {
	CompanyID      int64                 `json:"company_id"`
	Version        int                   `json:"version"`
	Contact        sourcing.ContactInput `json:"contact"`
	IdempotencyKey string                `json:"idempotency_key"`
}
type ImportArgs struct {
	Import         sourcing.ImportInput `json:"import"`
	IdempotencyKey string               `json:"idempotency_key"`
}
type ImportPreviewArgs struct {
	Import sourcing.ImportInput `json:"import"`
}
type ApproveArgs struct {
	ID             int64  `json:"id"`
	Version        int    `json:"version"`
	ContactID      int64  `json:"contact_id"`
	Confirm        bool   `json:"confirm"`
	IdempotencyKey string `json:"idempotency_key"`
}
