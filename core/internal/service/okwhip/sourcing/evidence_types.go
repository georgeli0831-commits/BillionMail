package sourcing

type EvidenceInput struct {
	Field            string  `json:"field"`
	Value            string  `json:"value"`
	Kind             string  `json:"kind"`
	SourceURL        string  `json:"source_url"`
	ImportBatchID    int64   `json:"import_batch_id"`
	ImportRow        int     `json:"import_row"`
	RetrievedAt      int64   `json:"retrieved_at"`
	Excerpt          string  `json:"excerpt"`
	Label            string  `json:"label"`
	BasisEvidenceIDs []int64 `json:"basis_evidence_ids"`
}

type ImportEvidenceSource struct {
	BatchID     int64  `json:"batch_id"`
	Row         int    `json:"row"`
	SourceName  string `json:"source_name"`
	SourceKind  string `json:"source_kind"`
	RetrievedAt int64  `json:"retrieved_at"`
}

type Evidence struct {
	ImportSources          []ImportEvidenceSource `json:"import_sources,omitempty"`
	ImportReferenceInvalid bool                   `json:"import_reference_invalid,omitempty"`
	ID                     int64                  `json:"id"`
	CompanyID              int64                  `json:"company_id"`
	EvidenceInput
	CreatedAt int64 `json:"created_at"`
	UpdatedAt int64 `json:"updated_at"`
}

type ContactInput struct {
	Name               string `json:"name"`
	Role               string `json:"role"`
	Email              string `json:"email"`
	EmailSourceURL     string `json:"email_source_url"`
	EmailSourceKind    string `json:"email_source_kind"`
	VerificationStatus string `json:"verification_status"`
	Checker            string `json:"checker"`
	CheckedAt          int64  `json:"checked_at"`
}

type Contact struct {
	ID        int64 `json:"id"`
	CompanyID int64 `json:"company_id"`
	ContactInput
	Suppressed bool `json:"suppressed"`
	// AuditArchived marks a duplicate the customer audit archived. It is a
	// display flag only; the row is unchanged.
	AuditArchived bool  `json:"audit_archived,omitempty"`
	CreatedAt     int64 `json:"created_at"`
	UpdatedAt     int64 `json:"updated_at"`
}

type ImportInput struct {
	StrategyID           int64          `json:"strategy_id"`
	StrategyVersion      int            `json:"strategy_version"`
	SourceKind           string         `json:"source_kind"`
	SourceName           string         `json:"source_name"`
	TermsNote            string         `json:"terms_note"`
	TermsConfirmed       bool           `json:"terms_confirmed"`
	FileName             string         `json:"file_name"`
	ClientDeclaredSHA256 string         `json:"client_declared_sha256"`
	Columns              []string       `json:"columns"`
	Mapping              map[string]int `json:"mapping"`
	Rows                 [][]string     `json:"rows"`
	RetrievedAt          int64          `json:"retrieved_at"`
}

type ImportRowError struct {
	Row  int    `json:"row"`
	Code string `json:"code"`
}

type ImportSample struct {
	Row     int          `json:"row"`
	Company CompanyInput `json:"company"`
	Email   string       `json:"email"`
}

type DuplicateSuggestion struct {
	Row       int    `json:"row"`
	OtherRow  int    `json:"other_row,omitempty"`
	CompanyID int64  `json:"company_id,omitempty"`
	Reason    string `json:"reason"`
}

type ImportAction struct {
	Row         int    `json:"row"`
	CompanyID   int64  `json:"company_id,omitempty"`
	Disposition string `json:"disposition"`
	Reason      string `json:"reason"`
}

type ImportPreview struct {
	Actions                       []ImportAction        `json:"actions"`
	NewCount                      int                   `json:"new_count"`
	ReusedCount                   int                   `json:"reused_count"`
	ReviewCount                   int                   `json:"review_count"`
	ConflictCount                 int                   `json:"conflict_count"`
	Count                         int                   `json:"count"`
	Samples                       []ImportSample        `json:"samples"`
	Errors                        []ImportRowError      `json:"errors"`
	ErrorsTotal                   int                   `json:"errors_total"`
	ErrorsTruncated               bool                  `json:"errors_truncated"`
	DuplicateSuggestions          []DuplicateSuggestion `json:"duplicate_suggestions"`
	DuplicateSuggestionsTruncated bool                  `json:"duplicate_suggestions_truncated"`
	SuppressedRows                []int                 `json:"suppressed_rows"`
	CanonicalPayloadSHA256        string                `json:"canonical_payload_sha256"`
	ClientDeclaredSHA256          string                `json:"client_declared_sha256"`
}

type ImportResult struct {
	BatchName              string  `json:"batch_name"`
	NewCount               int     `json:"new_count"`
	ReusedCount            int     `json:"reused_count"`
	ReviewCount            int     `json:"review_count"`
	ConflictCount          int     `json:"conflict_count"`
	BatchID                int64   `json:"batch_id"`
	Count                  int     `json:"count"`
	CompanyIDs             []int64 `json:"company_ids"`
	Source                 string  `json:"source"`
	ClientDeclaredSHA256   string  `json:"client_declared_sha256"`
	CanonicalPayloadSHA256 string  `json:"canonical_payload_sha256"`
}

type ImportBatch struct {
	BatchName              string         `json:"batch_name"`
	ID                     int64          `json:"id"`
	StrategyID             int64          `json:"strategy_id"`
	StrategyVersion        int            `json:"strategy_version"`
	Source                 string         `json:"source"`
	SourceKind             string         `json:"source_kind"`
	SourceName             string         `json:"source_name"`
	TermsNote              string         `json:"terms_note"`
	FileName               string         `json:"file_name"`
	ClientDeclaredSHA256   string         `json:"client_declared_sha256"`
	CanonicalPayloadSHA256 string         `json:"canonical_payload_sha256"`
	ColumnMapping          map[string]int `json:"column_mapping"`
	Columns                []string       `json:"columns"`
	RowCount               int            `json:"row_count"`
	RetrievedAt            int64          `json:"retrieved_at"`
	CreatedAt              int64          `json:"created_at"`
	UpdatedAt              int64          `json:"updated_at"`
}
