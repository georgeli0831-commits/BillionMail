// Okwhip modification, 2026-11-28: opt-in, repeatable BM1 schema statements.
package okwhip

func SchemaStatements() []string {
	return []string{
		`ALTER TABLE api_mail_logs ADD COLUMN IF NOT EXISTS external_id VARCHAR(64)`,
		`CREATE INDEX IF NOT EXISTS okwhip_api_mail_external_id ON api_mail_logs(external_id) WHERE external_id IS NOT NULL`,
		`CREATE TABLE IF NOT EXISTS okwhip_send_ids (
 key_fingerprint CHAR(64) NOT NULL, external_id VARCHAR(64) NOT NULL,
 log_id INTEGER NOT NULL, message_id TEXT NOT NULL, created_at BIGINT NOT NULL,
 PRIMARY KEY(key_fingerprint,external_id))`,
		`CREATE INDEX IF NOT EXISTS okwhip_send_ids_created_at ON okwhip_send_ids(created_at)`,
	}
}
