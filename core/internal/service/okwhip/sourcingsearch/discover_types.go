package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"errors"
)

var ErrDiscoveryUnavailable = errors.New("discovery storage unavailable")

// DiscoveryInput is a single provider page, not a promise that public search
// supports every saved company filter. Unsupported fields are retained below.
type DiscoveryInput struct {
	StrategyID      int64            `json:"strategy_id"`
	StrategyVersion int              `json:"strategy_version"`
	Filters         sourcing.Filters `json:"filters"`
	Query           string           `json:"query"`
	Count           int              `json:"count"`
	Offset          int              `json:"offset"`
	SearchLang      string           `json:"search_lang"`
	UILang          string           `json:"ui_lang"`
}

type DiscoveryRun struct {
	ID                   string         `json:"id"`
	Version              int            `json:"version"`
	Provider             string         `json:"provider"`
	Status               string         `json:"status"`
	Input                DiscoveryInput `json:"input"`
	ProviderQuery        BraveQuery     `json:"provider_query"`
	FiltersOverridden    bool           `json:"filters_overridden"`
	Applied              []string       `json:"applied"`
	Unsupported          []string       `json:"unsupported"`
	Results              []BraveResult  `json:"results"`
	RequestsReserved     int            `json:"requests_reserved"`
	RequestsUsed         int            `json:"requests_used"`
	MaxQueries           int            `json:"max_queries"`
	ChargeUncertain      bool           `json:"charge_uncertain"`
	MoreResultsAvailable bool           `json:"more_results_available"`
	NextOffset           *int           `json:"next_offset"`
	SkippedResults       int            `json:"skipped_results"`
	QueryAltered         bool           `json:"query_altered"`
	ErrorCode            string         `json:"error_code"`
	CreatedAt            int64          `json:"created_at"`
	UpdatedAt            int64          `json:"updated_at"`
}

func DiscoverySchemaStatements() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS okwhip_sourcing_discovery_runs (
 id VARCHAR(32) PRIMARY KEY, version INTEGER NOT NULL DEFAULT 1, status VARCHAR(24) NOT NULL,
 actor_id BIGINT NOT NULL, actor_label TEXT NOT NULL, actor_source TEXT NOT NULL,
 principal JSONB NOT NULL, input_hash CHAR(64) NOT NULL, data JSONB NOT NULL,
 worker_id VARCHAR(32) NOT NULL DEFAULT '', lease_until BIGINT NOT NULL DEFAULT 0,
 created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS okwhip_sourcing_discovery_queue ON okwhip_sourcing_discovery_runs(status,created_at)`,
		`CREATE TABLE IF NOT EXISTS okwhip_sourcing_discovery_audit (
 id BIGSERIAL PRIMARY KEY, actor_id BIGINT NOT NULL, actor_label TEXT NOT NULL, source TEXT NOT NULL,
 idempotency_key VARCHAR(128) NOT NULL, input_hash CHAR(64) NOT NULL,
 run_id VARCHAR(32) NOT NULL REFERENCES okwhip_sourcing_discovery_runs(id),
 created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL, UNIQUE(actor_id,idempotency_key))`,
	}
}
