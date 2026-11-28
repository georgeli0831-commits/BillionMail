package unsubscribe

// SchemaStatements are called at enabled startup only. Consumer operations
// never create, repair, truncate or drop storage, including after flags turn off.
func SchemaStatements() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS okwhip_unsubscribe_tokens (
 id BIGSERIAL PRIMARY KEY, token_hash CHAR(64) NOT NULL UNIQUE,
 purpose TEXT NOT NULL DEFAULT 'unsubscribe' CHECK(purpose='unsubscribe'),
 recipient TEXT NOT NULL, group_id BIGINT NOT NULL, api_template_id BIGINT NOT NULL DEFAULT 0,
 task_id BIGINT NOT NULL DEFAULT 0, log_id BIGINT NOT NULL DEFAULT 0, item_id BIGINT NOT NULL DEFAULT 0,
 provenance VARCHAR(64) NOT NULL, issued_at BIGINT NOT NULL, expires_at BIGINT NOT NULL,
 created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS okwhip_unsubscribe_audit (
 id BIGSERIAL PRIMARY KEY, suppression_id BIGINT NOT NULL UNIQUE,
 actor TEXT NOT NULL CHECK(actor IN ('public','system')),
 source TEXT NOT NULL CHECK(source IN ('u2_token','u2_manual','u2_legacy')),
 token_id BIGINT NOT NULL DEFAULT 0, group_id BIGINT NOT NULL DEFAULT 0,
 api_template_id BIGINT NOT NULL DEFAULT 0, task_id BIGINT NOT NULL DEFAULT 0,
 log_id BIGINT NOT NULL DEFAULT 0, item_id BIGINT NOT NULL DEFAULT 0,
 created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS okwhip_unsubscribe_limits (
 id BIGSERIAL PRIMARY KEY, key_hash CHAR(64) NOT NULL, bucket_seconds INTEGER NOT NULL,
 window_start BIGINT NOT NULL, attempts INTEGER NOT NULL DEFAULT 0,
 created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL,
 UNIQUE(key_hash,bucket_seconds,window_start))`,
		`SELECT id,token_hash,purpose,recipient,group_id,api_template_id,task_id,log_id,item_id,provenance,issued_at,expires_at,created_at,updated_at FROM okwhip_unsubscribe_tokens LIMIT 0`,
		`SELECT id,suppression_id,actor,source,token_id,group_id,api_template_id,task_id,log_id,item_id,created_at,updated_at FROM okwhip_unsubscribe_audit LIMIT 0`,
		`SELECT id,key_hash,bucket_seconds,window_start,attempts,created_at,updated_at FROM okwhip_unsubscribe_limits LIMIT 0`,
	}
}
