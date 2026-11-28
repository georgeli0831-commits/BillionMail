// Okwhip modification, 2026-11-29: repeatable BM2 schema; no upstream alteration.
package webhook

func SchemaStatements() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS okwhip_webhook_source (
 id BIGSERIAL PRIMARY KEY, dedupe_key TEXT NOT NULL UNIQUE,
 kind TEXT NOT NULL CHECK(kind IN ('delivery','unsubscribed')),
 queue_id TEXT, recipient TEXT, event_type TEXT NOT NULL,
 dsn_status TEXT, diagnostic TEXT, occurred_at TIMESTAMPTZ NOT NULL,
 captured_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
 next_resolve_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
 state TEXT NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','resolved','expired','ignored')),
 api_template_id BIGINT, group_id BIGINT, contact_id BIGINT, transition BIGINT,
 event_id UUID, acknowledged_at TIMESTAMPTZ,
 created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
 updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE INDEX IF NOT EXISTS okwhip_webhook_source_pending ON okwhip_webhook_source(state,next_resolve_at)`,
		`CREATE TABLE IF NOT EXISTS okwhip_webhook_mappings (
 queue_id TEXT NOT NULL, message_id TEXT NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
 updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
 PRIMARY KEY(queue_id,message_id))`,
		`CREATE TABLE IF NOT EXISTS okwhip_webhook_api_refs (
 log_id BIGINT PRIMARY KEY, message_id TEXT NOT NULL, recipient TEXT NOT NULL,
 external_id TEXT, api_template_id BIGINT NOT NULL, group_id BIGINT,
 created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
 updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE INDEX IF NOT EXISTS okwhip_webhook_api_refs_message ON okwhip_webhook_api_refs(message_id,recipient)`,
		`CREATE TABLE IF NOT EXISTS okwhip_webhook_contact_generations (
 contact_id BIGINT PRIMARY KEY, generation BIGINT NOT NULL DEFAULT 0,
 created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
 updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE TABLE IF NOT EXISTS okwhip_webhook_events (
 event_id UUID PRIMARY KEY, dedupe_key TEXT NOT NULL UNIQUE,
 created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
 updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE TABLE IF NOT EXISTS okwhip_webhook_outbox (
 id BIGSERIAL PRIMARY KEY, event_id UUID NOT NULL UNIQUE,
 dedupe_key TEXT NOT NULL UNIQUE, type TEXT NOT NULL,
 payload JSONB NOT NULL, body_utf8 BYTEA NOT NULL,
 status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','delivered','dead')),
 attempts INTEGER NOT NULL DEFAULT 0, next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
 last_error VARCHAR(500) NOT NULL DEFAULT '', created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
 delivered_at TIMESTAMPTZ, updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE INDEX IF NOT EXISTS okwhip_webhook_outbox_due ON okwhip_webhook_outbox(status,next_attempt_at)`,
	}
}
