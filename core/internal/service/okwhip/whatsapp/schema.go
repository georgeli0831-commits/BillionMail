package whatsapp

// SchemaStatements belongs to startup migration only. Requests never run DDL.
func SchemaStatements() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS okwhip_whatsapp_identities (
 id BIGSERIAL PRIMARY KEY, version INTEGER NOT NULL DEFAULT 1,
 company_id BIGINT NOT NULL REFERENCES okwhip_sourcing_companies(id),
 account_ref VARCHAR(100) NOT NULL, user_id VARCHAR(200) NOT NULL,
 phone VARCHAR(16) NOT NULL DEFAULT '', display_name VARCHAR(200) NOT NULL, notes TEXT NOT NULL DEFAULT '',
 consent_status VARCHAR(16) NOT NULL DEFAULT 'unknown', consent_source TEXT NOT NULL DEFAULT '',
 consent_at BIGINT NOT NULL DEFAULT 0, consent_declared_by TEXT NOT NULL DEFAULT '',
 official_window_status VARCHAR(16) NOT NULL DEFAULT 'unknown',
 last_official_inbound_at BIGINT NOT NULL DEFAULT 0, official_window_expires_at BIGINT NOT NULL DEFAULT 0,
 blocked BOOLEAN NOT NULL DEFAULT FALSE, block_reason TEXT NOT NULL DEFAULT '',
 created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL,
 UNIQUE(account_ref,user_id), CHECK(consent_status IN ('unknown','opted_in','opted_out')),
 CHECK(official_window_status IN ('unknown','open','closed')))`,
		`ALTER TABLE okwhip_whatsapp_identities ADD COLUMN IF NOT EXISTS official_window_status VARCHAR(16) NOT NULL DEFAULT 'unknown'`,
		`ALTER TABLE okwhip_whatsapp_identities ADD COLUMN IF NOT EXISTS last_official_inbound_at BIGINT NOT NULL DEFAULT 0`,
		`ALTER TABLE okwhip_whatsapp_identities ADD COLUMN IF NOT EXISTS official_window_expires_at BIGINT NOT NULL DEFAULT 0`,
		`CREATE UNIQUE INDEX IF NOT EXISTS okwhip_whatsapp_account_phone ON okwhip_whatsapp_identities(account_ref,phone) WHERE phone<>''`,
		`CREATE INDEX IF NOT EXISTS okwhip_whatsapp_company ON okwhip_whatsapp_identities(company_id,updated_at)`,
		`CREATE TABLE IF NOT EXISTS okwhip_whatsapp_events (
 id BIGSERIAL PRIMARY KEY, identity_id BIGINT NOT NULL REFERENCES okwhip_whatsapp_identities(id),
 kind VARCHAR(24) NOT NULL, source VARCHAR(16) NOT NULL DEFAULT 'manual', actor TEXT NOT NULL,
 direction VARCHAR(12) NOT NULL DEFAULT 'note', text TEXT NOT NULL, related_id BIGINT NOT NULL DEFAULT 0,
 occurred_at BIGINT NOT NULL DEFAULT 0, created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS okwhip_whatsapp_timeline ON okwhip_whatsapp_events(identity_id,id)`,
		`CREATE TABLE IF NOT EXISTS okwhip_whatsapp_drafts (
 id BIGSERIAL PRIMARY KEY, identity_id BIGINT NOT NULL REFERENCES okwhip_whatsapp_identities(id),
 version INTEGER NOT NULL DEFAULT 1, kind VARCHAR(20) NOT NULL, purpose VARCHAR(16) NOT NULL DEFAULT 'service', text TEXT NOT NULL DEFAULT '',
 caption TEXT NOT NULL DEFAULT '', image_url TEXT NOT NULL DEFAULT '', language VARCHAR(16) NOT NULL DEFAULT '',
 source VARCHAR(16) NOT NULL DEFAULT 'manual', status VARCHAR(16) NOT NULL DEFAULT 'draft',
 created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL,
 CHECK(kind IN ('text','image_caption')), CHECK(status='draft'), CHECK(purpose='service'))`,
		`ALTER TABLE okwhip_whatsapp_drafts ADD COLUMN IF NOT EXISTS purpose VARCHAR(16) NOT NULL DEFAULT 'service'`,
		`CREATE INDEX IF NOT EXISTS okwhip_whatsapp_draft_identity ON okwhip_whatsapp_drafts(identity_id,id)`,
		`CREATE TABLE IF NOT EXISTS okwhip_whatsapp_tasks (
 id BIGSERIAL PRIMARY KEY, identity_id BIGINT NOT NULL REFERENCES okwhip_whatsapp_identities(id),
 version INTEGER NOT NULL DEFAULT 1, title TEXT NOT NULL, due_at BIGINT NOT NULL DEFAULT 0,
 status VARCHAR(16) NOT NULL DEFAULT 'open', source VARCHAR(16) NOT NULL DEFAULT 'manual',
 created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL, CHECK(status IN ('open','done')))`,
		`CREATE INDEX IF NOT EXISTS okwhip_whatsapp_task_identity ON okwhip_whatsapp_tasks(identity_id,id)`,
		`CREATE TABLE IF NOT EXISTS okwhip_whatsapp_audit (
 id BIGSERIAL PRIMARY KEY, action VARCHAR(32) NOT NULL, actor_id BIGINT NOT NULL,
 actor_label TEXT NOT NULL, source TEXT NOT NULL, idempotency_key VARCHAR(128) NOT NULL,
 input_hash CHAR(64) NOT NULL, result JSONB NOT NULL, created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL,
 UNIQUE(actor_id,idempotency_key))`,
	}
}
