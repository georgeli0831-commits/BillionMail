// Package sourcingai runs bounded, source-cited research and screening jobs.
// It never approves a prospect, guesses an address, or sends mail.
package sourcingai

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"billionmail-core/internal/service/okwhip/sourcingweb"
	"context"

	"github.com/gogf/gf/v2/database/gdb"
)

type CompanyURLs struct {
	CompanyID int64    `json:"company_id"`
	URLs      []string `json:"urls"`
}
type StartInput struct {
	StrategyID      int64            `json:"strategy_id"`
	StrategyVersion int              `json:"strategy_version"`
	CompanyIDs      []int64          `json:"company_ids"`
	Filters         sourcing.Filters `json:"filters"`
	Mode            string           `json:"mode"`
	SupplierName    string           `json:"supplier_name"`
	ModelID         string           `json:"model_id"`
	URLs            []CompanyURLs    `json:"urls"`
	TargetChannel   string           `json:"target_channel,omitempty"`
}
type ModelChoice struct {
	SupplierName string `json:"supplier_name"`
	ModelID      string `json:"model_id"`
	Title        string `json:"title"`
	Configured   bool   `json:"configured"`
}
type Status struct {
	Enabled         bool          `json:"enabled"`
	ResearchEnabled bool          `json:"research_enabled"`
	Configured      bool          `json:"configured"`
	Status          string        `json:"status"`
	Models          []ModelChoice `json:"models"`
	TokenBudgetNote string        `json:"token_budget_note"`
}
type Budget struct {
	MaxPages             int  `json:"max_pages"`
	MaxHTTPRequests      int  `json:"max_http_requests"`
	MaxModelCalls        int  `json:"max_model_calls"`
	MaxTokens            int  `json:"max_tokens"`
	Pages                int  `json:"pages"`
	HTTPRequests         int  `json:"http_requests"`
	ModelCalls           int  `json:"model_calls"`
	ReservedTokens       int  `json:"reserved_tokens"`
	ReportedInputTokens  int  `json:"reported_input_tokens"`
	ReportedOutputTokens int  `json:"reported_output_tokens"`
	ReportedTotalTokens  int  `json:"reported_total_tokens"`
	UsageUncertain       bool `json:"usage_uncertain"`
}
type Run struct {
	ID                string            `json:"id"`
	Version           int               `json:"version"`
	StrategyID        int64             `json:"strategy_id"`
	StrategyVersion   int               `json:"strategy_version"`
	Filters           sourcing.Filters  `json:"filters"`
	Mode              string            `json:"mode"`
	TargetChannel     string            `json:"target_channel,omitempty"`
	ExecutionMode     string            `json:"execution_mode"`
	SupplierName      string            `json:"supplier_name"`
	ModelID           string            `json:"model_id"`
	Status            string            `json:"status"`
	Completed         int               `json:"completed"`
	Total             int               `json:"total"`
	ErrorCode         string            `json:"error_code"`
	OutputErrorReason OutputErrorReason `json:"output_error_reason,omitempty"`
	Budget            Budget            `json:"budget"`
	CreatedAt         int64             `json:"created_at"`
	UpdatedAt         int64             `json:"updated_at"`
}
type SubScore struct {
	Value       *int     `json:"value"`
	Reason      string   `json:"reason"`
	EvidenceIDs []int64  `json:"evidence_ids"`
	Unknowns    []string `json:"unknowns"`
}
type Screening struct {
	Excluded           bool     `json:"excluded"`
	ExclusionReason    string   `json:"exclusion_reason"`
	FoodFit            SubScore `json:"food_fit"`
	PurchaseSignal     SubScore `json:"purchase_signal"`
	EvidenceConfidence SubScore `json:"evidence_confidence"`
}
type Finding struct {
	Field            string  `json:"field"`
	Value            string  `json:"value"`
	Label            string  `json:"label"`
	Quote            string  `json:"quote"`
	SourceURL        string  `json:"source_url"`
	RetrievedAt      int64   `json:"retrieved_at"`
	EvidenceID       int64   `json:"evidence_id"`
	BasisEvidenceIDs []int64 `json:"basis_evidence_ids"`
}
type CompanyResult struct {
	CompanyID         int64             `json:"company_id"`
	CompanyVersion    int               `json:"company_version"`
	ResultVersion     int               `json:"result_version"`
	Name              string            `json:"name"`
	Status            string            `json:"status"`
	ErrorCode         string            `json:"error_code"`
	OutputErrorReason OutputErrorReason `json:"output_error_reason,omitempty"`
	Findings          []Finding         `json:"findings"`
	OutputWarnings    []OutputWarning   `json:"output_warnings,omitempty"`
	Screening         Screening         `json:"screening"`
	FilterResult      FilterResult      `json:"filter_result"`
	DetailsTruncated  bool              `json:"details_truncated"`
	PagesUsed         int               `json:"pages_used"`
	UnchangedPages    int               `json:"unchanged_pages"`
}
type FilterResult struct {
	Classification       string                     `json:"classification"`
	Conditions           []sourcingsearch.Condition `json:"conditions"`
	Applied              []string                   `json:"applied"`
	Unsupported          []string                   `json:"unsupported"`
	CorpusTruncated      bool                       `json:"corpus_truncated"`
	EvidenceCompleteness int                        `json:"evidence_completeness"`
}
type Result struct {
	Run       Run             `json:"run"`
	Companies []CompanyResult `json:"companies"`
}
type Store struct {
	DB        gdb.DB
	fetch     func(context.Context, string, func(context.Context) error) (sourcingweb.Page, error)
	loadModel func(string, string) (modelConfig, error)
	modelCall func(context.Context, modelConfig, modelRequest) (modelResponse, error)
	authorize func(context.Context, authz.Principal, authz.Action) error
}

func NewStore(db gdb.DB) *Store {
	fetcher, _ := sourcingweb.New(sourcingweb.Options{})
	return &Store{DB: db, fetch: fetcher.FetchBudget, loadModel: readModel, modelCall: callModel,
		authorize: func(ctx context.Context, p authz.Principal, a authz.Action) error {
			return authz.Authorize(ctx, db, p, a)
		}}
}
