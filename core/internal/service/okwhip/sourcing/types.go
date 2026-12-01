// Package sourcing owns the fork's customer-development data. UI and MCP use the
// same bounded services; adapters alone supply trusted Actor fields.
package sourcing

import (
	"context"

	"github.com/gogf/gf/v2/database/gdb"
)

type Store struct{ DB gdb.DB }

func NewStore(db gdb.DB) *Store { return &Store{DB: db} }

type Actor struct {
	ID             int64
	Label          string
	IdempotencyKey string
	Source         string
	Owner          bool
	AfterTx        func(context.Context, gdb.TX, any) error
}

type StrategyConfig struct {
	GroupID        int64    `json:"group_id"`
	Products       []string `json:"products"`
	BuyerRoles     []string `json:"buyer_roles"`
	Exclusions     []string `json:"exclusions"`
	AllowedSources []string `json:"allowed_sources"`
	RequiredFields []string `json:"required_fields"`
	MaxCompanies   int      `json:"max_companies"`
	MaxQueries     int      `json:"max_queries"`
	MaxPages       int      `json:"max_pages"`
	MaxModelCalls  int      `json:"max_model_calls"`
	MaxTokens      int      `json:"max_tokens"`
	ReviewMode     string   `json:"review_mode"`
	Filters        Filters  `json:"filters"`
}

type Strategy struct {
	ID        int64          `json:"id"`
	Version   int            `json:"version"`
	Name      string         `json:"name"`
	Status    string         `json:"status"`
	Config    StrategyConfig `json:"config"`
	CreatedAt int64          `json:"created_at"`
	UpdatedAt int64          `json:"updated_at"`
}

type StrategyPage struct {
	List  []Strategy `json:"list"`
	Total int        `json:"total"`
}

type Keyword struct {
	Term  string `json:"term"`
	Match string `json:"match"`
}

type PurchaseFilters struct {
	From         string   `json:"from"`
	To           string   `json:"to"`
	Products     []string `json:"products"`
	HSCodes      []string `json:"hs_codes"`
	MinShipments int      `json:"min_shipments"`
}

type Filters struct {
	SchemaVersion           int             `json:"schema_version"`
	IncludeAll              []Keyword       `json:"include_all"`
	IncludeAny              []Keyword       `json:"include_any"`
	Exclude                 []Keyword       `json:"exclude"`
	Countries               []string        `json:"countries"`
	States                  []string        `json:"states"`
	CompanyTypes            []string        `json:"company_types"`
	CompanyTypeLabels       []string        `json:"company_type_labels,omitempty"`
	Industries              []string        `json:"industries"`
	SizeBands               []string        `json:"size_bands"`
	Purchase                PurchaseFilters `json:"purchase"`
	Website                 string          `json:"website"`
	PublicEmail             string          `json:"public_email"`
	MinEvidenceCompleteness int             `json:"min_evidence_completeness"`
}

type CompanyInput struct {
	Name             string   `json:"name"`
	Domain           string   `json:"domain"`
	Country          string   `json:"country"`
	State            string   `json:"state"`
	EntityRole       string   `json:"entity_role"`
	CompanyType      string   `json:"company_type"`
	CompanyTypeLabel string   `json:"company_type_label,omitempty"`
	Industry         string   `json:"industry"`
	SizeBand         string   `json:"size_band"`
	Products         []string `json:"products"`
	HSCodes          []string `json:"hs_codes"`
	ShipmentDate     string   `json:"shipment_date"`
	ShipmentCount    int      `json:"shipment_count"`
	Notes            string   `json:"notes"`
}

type Company struct {
	ID              int64 `json:"id"`
	Version         int   `json:"version"`
	StrategyID      int64 `json:"strategy_id"`
	StrategyVersion int   `json:"strategy_version"`
	CompanyInput
	Status           string `json:"status"`
	ExclusionReason  string `json:"exclusion_reason"`
	ProspectID       int64  `json:"prospect_id"`
	DomainSuppressed bool   `json:"domain_suppressed"`
	CreatedAt        int64  `json:"created_at"`
	UpdatedAt        int64  `json:"updated_at"`
}

type CompanyPage struct {
	List  []Company `json:"list"`
	Total int       `json:"total"`
}

type MergeSuggestion struct {
	ID        int64  `json:"id"`
	CompanyID int64  `json:"company_id"`
	OtherID   int64  `json:"other_id"`
	Reason    string `json:"reason"`
	Status    string `json:"status"`
}

type CompanyDetail struct {
	Company                   Company           `json:"company"`
	Evidence                  []Evidence        `json:"evidence"`
	Contacts                  []Contact         `json:"contacts"`
	MergeSuggestions          []MergeSuggestion `json:"merge_suggestions"`
	MergeSuggestionsTotal     int               `json:"merge_suggestions_total"`
	MergeSuggestionsTruncated bool              `json:"merge_suggestions_truncated"`
	ImportBatches             []ImportBatch     `json:"import_batches"`
}
