package whatsappacquire

// SchemaStatements is applied only by the opt-in startup migration.
func SchemaStatements() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS okwhip_whatsapp_acquire_runs (
 id VARCHAR(32) PRIMARY KEY, version INTEGER NOT NULL DEFAULT 1, strategy_id BIGINT NOT NULL,
 strategy_version INTEGER NOT NULL, data JSONB NOT NULL, cursor_secret CHAR(64) NOT NULL,
 created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS okwhip_whatsapp_acquire_hits (
 id BIGSERIAL PRIMARY KEY, run_id VARCHAR(32) NOT NULL REFERENCES okwhip_whatsapp_acquire_runs(id),
 ordinal INTEGER NOT NULL, data JSONB NOT NULL, created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL,
 UNIQUE(run_id,ordinal))`,
		`CREATE TABLE IF NOT EXISTS okwhip_whatsapp_acquire_audit (
 id BIGSERIAL PRIMARY KEY, actor_id BIGINT NOT NULL, actor_label TEXT NOT NULL, source TEXT NOT NULL,
 idempotency_key VARCHAR(128) NOT NULL, input_hash CHAR(64) NOT NULL, result JSONB NOT NULL,
 created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL, UNIQUE(actor_id,idempotency_key))`,
	}
}
