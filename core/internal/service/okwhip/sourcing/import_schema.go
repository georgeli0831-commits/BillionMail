package sourcing

func ImportSchemaStatements() []string {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS okwhip_sourcing_import_members (
 id BIGSERIAL PRIMARY KEY,batch_id BIGINT NOT NULL REFERENCES okwhip_sourcing_imports(id),
 company_id BIGINT NOT NULL REFERENCES okwhip_sourcing_companies(id),source_row INTEGER NOT NULL,
 disposition TEXT NOT NULL,content_hash CHAR(64) NOT NULL,created_at BIGINT NOT NULL,updated_at BIGINT NOT NULL,
 UNIQUE(batch_id,source_row))`,
		`CREATE INDEX IF NOT EXISTS okwhip_sourcing_import_members_company ON okwhip_sourcing_import_members(company_id,batch_id)`,

		`CREATE TABLE IF NOT EXISTS okwhip_sourcing_import_defaults (
 id TEXT PRIMARY KEY,strategy_id BIGINT NOT NULL REFERENCES okwhip_sourcing_strategies(id),
 created_at BIGINT NOT NULL,updated_at BIGINT NOT NULL)`,
		// Preserve old source relationships without claiming a reconstructed row hash.
		`INSERT INTO okwhip_sourcing_import_members(batch_id,company_id,source_row,disposition,content_hash,created_at,updated_at)
 SELECT import_batch_id,id,import_row,'legacy','',created_at,updated_at FROM okwhip_sourcing_companies
 WHERE import_batch_id>0 AND import_row>0 ON CONFLICT(batch_id,source_row) DO NOTHING`,
	}
	return append(statements, ImportFactSchemaStatements()...)
}
