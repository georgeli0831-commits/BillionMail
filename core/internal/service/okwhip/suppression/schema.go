package suppression

func SchemaStatements() []string {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS okwhip_suppressions (
 id BIGSERIAL PRIMARY KEY, kind TEXT NOT NULL CHECK(kind IN ('email','domain')),
 value TEXT NOT NULL, reason TEXT NOT NULL, source TEXT NOT NULL,
 created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL, created_by TEXT NOT NULL,
 UNIQUE(kind,value))`,
		`CREATE TABLE IF NOT EXISTS okwhip_suppression_audit (
 id BIGSERIAL PRIMARY KEY, action TEXT NOT NULL, actor_id BIGINT NOT NULL,
 idempotency_key VARCHAR(128) NOT NULL, input_hash CHAR(64) NOT NULL,
 result JSONB NOT NULL, created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL,
 UNIQUE(actor_id,idempotency_key))`,
		`CREATE UNIQUE INDEX IF NOT EXISTS okwhip_suppression_d1_import_once
 ON okwhip_suppression_audit(action) WHERE action='import_d1'`,
	}
	return append(statements, DispatchSchemaStatements()...)
}
