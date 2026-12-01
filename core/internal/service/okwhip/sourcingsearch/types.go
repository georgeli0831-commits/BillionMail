// Package sourcingsearch searches a bounded, immutable view of the imported
// company pool. Search prepares review work and never approves or sends mail.
package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/sourcing"

	"github.com/gogf/gf/v2/database/gdb"
)

type Store struct{ DB gdb.DB }

func NewStore(db gdb.DB) *Store { return &Store{DB: db} }

type StartInput struct {
	StrategyID      int64            `json:"strategy_id"`
	StrategyVersion int              `json:"strategy_version"`
	Filters         sourcing.Filters `json:"filters"`
	Limit           int              `json:"limit"`
}

type Counts struct {
	Scanned  int `json:"scanned"`
	Matched  int `json:"matched"`
	Unknown  int `json:"unknown"`
	Failed   int `json:"failed"`
	Excluded int `json:"excluded"`
	Omitted  int `json:"omitted"`
}

type BudgetUsed struct {
	SearchQueries int `json:"search_queries"`
	WebPages      int `json:"web_pages"`
	ModelCalls    int `json:"model_calls"`
	Tokens        int `json:"tokens"`
	LocalRows     int `json:"local_rows"`
}

type Run struct {
	ID                string           `json:"id"`
	Version           int              `json:"version"`
	StrategyID        int64            `json:"strategy_id"`
	StrategyVersion   int              `json:"strategy_version"`
	StrategyName      string           `json:"strategy_name"`
	Filters           sourcing.Filters `json:"filters"`
	FiltersOverridden bool             `json:"filters_overridden"`
	Source            string           `json:"source"`
	Status            string           `json:"status"`
	Applied           []string         `json:"applied"`
	Unsupported       []string         `json:"unsupported"`
	Counts            Counts           `json:"counts"`
	ScanCap           int              `json:"scan_cap"`
	Limit             int              `json:"limit"`
	PagesUsed         int              `json:"pages_used"`
	ResultPages       int              `json:"result_pages"`
	BudgetUsed        BudgetUsed       `json:"budget_used"`
	SourceTruncated   bool             `json:"source_truncated"`
	TruncationReason  string           `json:"truncation_reason"`
	CreatedAt         int64            `json:"created_at"`
	UpdatedAt         int64            `json:"updated_at"`
}

// A Citation describes the recorded source, not an independently verified
// claim about the company. Imported file identities remain client-declared.
type Citation struct {
	ID            int64  `json:"id"`
	SourceURL     string `json:"source_url"`
	ImportBatchID int64  `json:"import_batch_id"`
	ImportRow     int    `json:"import_row"`
	RetrievedAt   int64  `json:"retrieved_at"`
	ContactID     int64  `json:"contact_id"`
	RecordedAt    int64  `json:"recorded_at"`
}

type Condition struct {
	Field          string     `json:"field"`
	Term           string     `json:"term"`
	Status         string     `json:"status"`
	Actual         string     `json:"actual"`
	Reason         string     `json:"reason"`
	EvidenceStatus string     `json:"evidence_status"`
	Evidence       []Citation `json:"evidence"`
	SourceField    string     `json:"source_field"`
}

type Hit struct {
	CompanyID            int64       `json:"company_id"`
	CompanyVersion       int         `json:"company_version"`
	Name                 string      `json:"name"`
	Domain               string      `json:"domain"`
	Country              string      `json:"country"`
	State                string      `json:"state"`
	EntityRole           string      `json:"entity_role"`
	CompanyType          string      `json:"company_type"`
	CompanyTypeLabel     string      `json:"company_type_label,omitempty"`
	CompanyStatus        string      `json:"company_status"`
	DomainSuppressed     bool        `json:"domain_suppressed"`
	ContactSuppressed    bool        `json:"contact_suppressed"`
	Classification       string      `json:"classification"`
	Conditions           []Condition `json:"conditions"`
	CorpusTruncated      bool        `json:"corpus_truncated"`
	EvidenceCompleteness int         `json:"evidence_completeness"`
}

type Page struct {
	Run        Run    `json:"run"`
	Hits       []Hit  `json:"hits"`
	Unknowns   []Hit  `json:"unknowns"`
	NextCursor string `json:"next_cursor"`
	Total      int    `json:"total"`
}
