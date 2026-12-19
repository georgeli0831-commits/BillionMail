package customerbatch

// Parameters are explicitly bounded task inputs. Provider URLs, titles,
// snippets, contacts and raw errors have no place in this structure.
type Parameters struct {
	Query         string `json:"query,omitempty"`
	Domain        string `json:"domain,omitempty"`
	Country       string `json:"country,omitempty"`
	SearchLang    string `json:"search_lang,omitempty"`
	Mode          string `json:"mode,omitempty"`
	TargetChannel string `json:"target_channel,omitempty"`
}
type Input struct {
	Legacy      bool
	Family      string
	Provider    string
	Model       string
	Operation   string
	OriginKind  string
	OriginID    string
	SourceName  string
	StrategyID  int64
	Status      string
	StorageMode string
	Parameters  Parameters
	CreatedAt   int64
}
type Counts struct {
	Unprocessed int `json:"unprocessed_count"`
	Cancelled   int `json:"cancelled_count"`
	Unknown     int `json:"unknown_count"`
	New         int `json:"new_count"`
	Reused      int `json:"reused_count"`
	Review      int `json:"review_count"`
	Conflict    int `json:"conflict_count"`
	Failed      int `json:"failed_count"`
	Results     int `json:"result_count"`
}
type Batch struct {
	CountsKnown bool       `json:"counts_known"`
	ID          int64      `json:"id"`
	Date        string     `json:"batch_date"`
	Sequence    int64      `json:"daily_sequence"`
	Name        string     `json:"name"`
	Family      string     `json:"family"`
	Provider    string     `json:"provider"`
	Model       string     `json:"model"`
	Operation   string     `json:"operation"`
	OriginKind  string     `json:"origin_kind"`
	OriginID    string     `json:"origin_id"`
	SourceName  string     `json:"source_name"`
	StrategyID  int64      `json:"strategy_id"`
	Status      string     `json:"status"`
	StorageMode string     `json:"storage_mode"`
	Parameters  Parameters `json:"parameters"`
	Counts
	CreatedAt int64 `json:"created_at"`
	UpdatedAt int64 `json:"updated_at"`
}
type ListInput struct {
	Date       string `json:"date"`
	Family     string `json:"family"`
	Provider   string `json:"provider"`
	Status     string `json:"status"`
	OriginKind string `json:"origin_kind,omitempty"`
	OriginID   string `json:"origin_id,omitempty"`
	Limit      int    `json:"limit"`
	Offset     int    `json:"offset"`
}
type Page struct {
	List  []Batch `json:"list"`
	Total int     `json:"total"`
}
