package sourcing

import "billionmail-core/internal/service/okwhip/customerbatch"

// SchemaStatements is run by startup initialization, never by a request.
// JSONB columns contain the corresponding exported input/config structures.
func SchemaStatements() []string {
	statements := append(customerbatch.SchemaStatements(), []string{
		`CREATE TABLE IF NOT EXISTS okwhip_sourcing_strategies (
 id BIGSERIAL PRIMARY KEY, version INTEGER NOT NULL DEFAULT 1,
 name TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'active', config JSONB NOT NULL,
 created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS okwhip_sourcing_strategy_versions (
 id BIGSERIAL PRIMARY KEY, strategy_id BIGINT NOT NULL REFERENCES okwhip_sourcing_strategies(id),
 version INTEGER NOT NULL, name TEXT NOT NULL, status TEXT NOT NULL, config JSONB NOT NULL,
 created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL, UNIQUE(strategy_id,version))`,
		`CREATE TABLE IF NOT EXISTS okwhip_sourcing_companies (
 id BIGSERIAL PRIMARY KEY, version INTEGER NOT NULL DEFAULT 1,
 strategy_id BIGINT NOT NULL REFERENCES okwhip_sourcing_strategies(id), strategy_version INTEGER NOT NULL,
 name TEXT NOT NULL, normalized_name TEXT NOT NULL, domain TEXT NOT NULL DEFAULT '',
 country TEXT NOT NULL DEFAULT '', state TEXT NOT NULL DEFAULT '', entity_role TEXT NOT NULL,
 data JSONB NOT NULL, status TEXT NOT NULL DEFAULT 'candidate', exclusion_reason TEXT NOT NULL DEFAULT '',
 prospect_id BIGINT NOT NULL DEFAULT 0, import_batch_id BIGINT NOT NULL DEFAULT 0,
 import_row INTEGER NOT NULL DEFAULT 0, created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS okwhip_sourcing_companies_lookup ON okwhip_sourcing_companies(strategy_id,status,id)`,
		`CREATE INDEX IF NOT EXISTS okwhip_sourcing_companies_domain ON okwhip_sourcing_companies(domain)`,
		`CREATE INDEX IF NOT EXISTS okwhip_sourcing_companies_name_state ON okwhip_sourcing_companies(normalized_name,state)`,
		`CREATE TABLE IF NOT EXISTS okwhip_sourcing_imports (
 id BIGSERIAL PRIMARY KEY, strategy_id BIGINT NOT NULL REFERENCES okwhip_sourcing_strategies(id),
 strategy_version INTEGER NOT NULL, source TEXT NOT NULL, source_kind TEXT NOT NULL,
 source_name TEXT NOT NULL, terms_note TEXT NOT NULL, file_name TEXT NOT NULL,
 client_declared_sha256 TEXT NOT NULL DEFAULT '', canonical_payload_sha256 TEXT NOT NULL,
 column_mapping JSONB NOT NULL, columns JSONB NOT NULL, row_count INTEGER NOT NULL,
 retrieved_at BIGINT NOT NULL, created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS okwhip_sourcing_evidence (
 id BIGSERIAL PRIMARY KEY, company_id BIGINT NOT NULL REFERENCES okwhip_sourcing_companies(id),
 data JSONB NOT NULL, created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS okwhip_sourcing_evidence_company ON okwhip_sourcing_evidence(company_id,id)`,
		`CREATE TABLE IF NOT EXISTS okwhip_sourcing_contacts (
 id BIGSERIAL PRIMARY KEY, company_id BIGINT NOT NULL REFERENCES okwhip_sourcing_companies(id),
 email TEXT NOT NULL, data JSONB NOT NULL, created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL,
 UNIQUE(company_id,email))`,
		`CREATE TABLE IF NOT EXISTS okwhip_sourcing_merge_suggestions (
 id BIGSERIAL PRIMARY KEY, company_id BIGINT NOT NULL REFERENCES okwhip_sourcing_companies(id),
 other_id BIGINT NOT NULL REFERENCES okwhip_sourcing_companies(id), reason TEXT NOT NULL,
 status TEXT NOT NULL DEFAULT 'open', created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL,
 UNIQUE(company_id,other_id), CHECK(company_id<other_id))`,
		`CREATE TABLE IF NOT EXISTS okwhip_sourcing_prospects (
 id BIGSERIAL PRIMARY KEY, company_id BIGINT NOT NULL UNIQUE REFERENCES okwhip_sourcing_companies(id),
 contact_id BIGINT NOT NULL REFERENCES okwhip_sourcing_contacts(id), group_id BIGINT NOT NULL,
 original_contact_id BIGINT NOT NULL, email TEXT NOT NULL, email_source_url TEXT NOT NULL,
 stage TEXT NOT NULL DEFAULT 'new', created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS okwhip_sourcing_merge_other ON okwhip_sourcing_merge_suggestions(other_id,id)`,
		`CREATE TABLE IF NOT EXISTS okwhip_sourcing_audit (
 id BIGSERIAL PRIMARY KEY, action TEXT NOT NULL, actor_id BIGINT NOT NULL, actor_label TEXT NOT NULL,
 source TEXT NOT NULL, idempotency_key TEXT NOT NULL, input_hash TEXT NOT NULL, result JSONB NOT NULL,
 created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL, UNIQUE(actor_id,idempotency_key))`,
	}...)
	statements = append(statements, LabelSchemaStatements()...)
	return append(statements, ImportSchemaStatements()...)
}
