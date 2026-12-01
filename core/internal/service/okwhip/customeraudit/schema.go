// Package customeraudit reviews the customer development data held in
// PostgreSQL for duplicates and conflicts (okwhip modification, 2026-12-01).
//
// Scope: sourcing candidates/companies, prospects, company contacts, the
// original BillionMail contacts and WhatsApp identities. The website D1
// inquiries are not synchronized in this round and are out of scope.
//
// Safety model:
//   - A run scans a snapshot (id <= max id at creation) in cursor batches and
//     reports real totals; it never samples the first N rows as "full".
//   - Candidate pairs are deterministic keys. A saved, enabled model may only
//     add a suggestion with evidence references to the members' own fields.
//     It never runs SQL, sends mail, approves, or invents contact data, and a
//     failed paid call is never retried automatically.
//   - Clean-up is a logical, reversible archive inside this module's own
//     tables. Original rows, history foreign keys, notes, sources,
//     suppressions and WhatsApp consent are never modified or deleted.
package customeraudit

// PolicyVersion is stored on every run, finding and action. A finding made
// under another policy cannot be applied; it has to be rescanned.
const PolicyVersion = "customer-audit-2026-12-01.4"

// SchemaStatements is run by startup initialization, never by a request.
func SchemaStatements() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS okwhip_customer_audit_runs (
 id BIGSERIAL PRIMARY KEY, version INTEGER NOT NULL DEFAULT 1, policy_version TEXT NOT NULL,
 scope JSONB NOT NULL, snapshot JSONB NOT NULL, cursor JSONB NOT NULL, state TEXT NOT NULL,
 total BIGINT NOT NULL DEFAULT 0, processed BIGINT NOT NULL DEFAULT 0, skipped_archived BIGINT NOT NULL DEFAULT 0,
 duplicates BIGINT NOT NULL DEFAULT 0, conflicts BIGINT NOT NULL DEFAULT 0, reviews BIGINT NOT NULL DEFAULT 0,
 failures BIGINT NOT NULL DEFAULT 0, ai_calls BIGINT NOT NULL DEFAULT 0, ai_failures BIGINT NOT NULL DEFAULT 0,
 ai_input_tokens BIGINT NOT NULL DEFAULT 0, ai_output_tokens BIGINT NOT NULL DEFAULT 0,
 error TEXT NOT NULL DEFAULT '', created_by BIGINT NOT NULL, idempotency_key TEXT NOT NULL,
 created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL, completed_at BIGINT NOT NULL DEFAULT 0,
 UNIQUE(created_by,idempotency_key),
 CHECK(state IN ('scanning','pairing','completed','failed','cancelled')))`,
		`CREATE TABLE IF NOT EXISTS okwhip_customer_audit_entities (
 run_id BIGINT NOT NULL REFERENCES okwhip_customer_audit_runs(id), kind TEXT NOT NULL, entity_id BIGINT NOT NULL,
 fingerprint TEXT NOT NULL, summary JSONB NOT NULL, PRIMARY KEY(run_id,kind,entity_id))`,
		`CREATE TABLE IF NOT EXISTS okwhip_customer_audit_keys (
 run_id BIGINT NOT NULL REFERENCES okwhip_customer_audit_runs(id), key_type TEXT NOT NULL, key_value TEXT NOT NULL,
 kind TEXT NOT NULL, entity_id BIGINT NOT NULL, PRIMARY KEY(run_id,key_type,key_value,kind,entity_id))`,
		`CREATE TABLE IF NOT EXISTS okwhip_customer_audit_findings (
 id BIGSERIAL PRIMARY KEY, run_id BIGINT NOT NULL REFERENCES okwhip_customer_audit_runs(id),
 version INTEGER NOT NULL DEFAULT 1, policy_version TEXT NOT NULL, kind TEXT NOT NULL,
 class TEXT NOT NULL, key_type TEXT NOT NULL, key_value TEXT NOT NULL, members JSONB NOT NULL,
 reasons JSONB NOT NULL, truncated BOOLEAN NOT NULL DEFAULT FALSE, status TEXT NOT NULL DEFAULT 'open',
 ai_status TEXT NOT NULL DEFAULT 'none', ai_suggestion JSONB NOT NULL DEFAULT '{}'::jsonb,
 decided_by BIGINT NOT NULL DEFAULT 0, action_id BIGINT NOT NULL DEFAULT 0,
 created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL, UNIQUE(run_id,key_type,key_value,kind),
 CHECK(class IN ('exact','conflict','review','quality')),
 CHECK(status IN ('open','archived','linked','dismissed','stale')),
 CHECK(ai_status IN ('none','running','suggested','failed')))`,
		// Earlier test installs created the class check without 'quality'.
		`ALTER TABLE okwhip_customer_audit_findings DROP CONSTRAINT IF EXISTS okwhip_customer_audit_findings_class_check`,
		`ALTER TABLE okwhip_customer_audit_findings ADD CONSTRAINT okwhip_customer_audit_findings_class_check CHECK(class IN ('exact','conflict','review','quality'))`,
		`ALTER TABLE okwhip_customer_audit_runs ADD COLUMN IF NOT EXISTS drifted BIGINT NOT NULL DEFAULT 0`,
		// MCP execution: the client and token that created a run. 0 = owner UI.
		`ALTER TABLE okwhip_customer_audit_runs ADD COLUMN IF NOT EXISTS origin_client TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE okwhip_customer_audit_runs ADD COLUMN IF NOT EXISTS origin_token BIGINT NOT NULL DEFAULT 0`,
		`CREATE INDEX IF NOT EXISTS okwhip_customer_audit_runs_origin ON okwhip_customer_audit_runs(origin_token) WHERE origin_token>0`,
		`ALTER TABLE okwhip_customer_audit_runs ADD COLUMN IF NOT EXISTS quality BIGINT NOT NULL DEFAULT 0`,
		// Whole-run AI budget with reservations taken before each paid call.
		`ALTER TABLE okwhip_customer_audit_runs ADD COLUMN IF NOT EXISTS ai_budget_calls BIGINT NOT NULL DEFAULT 50`,
		`ALTER TABLE okwhip_customer_audit_runs ADD COLUMN IF NOT EXISTS ai_budget_tokens BIGINT NOT NULL DEFAULT 150000`,
		`ALTER TABLE okwhip_customer_audit_runs ADD COLUMN IF NOT EXISTS ai_reserved_calls BIGINT NOT NULL DEFAULT 0`,
		`ALTER TABLE okwhip_customer_audit_runs ADD COLUMN IF NOT EXISTS ai_reserved_tokens BIGINT NOT NULL DEFAULT 0`,
		`ALTER TABLE okwhip_customer_audit_runs ADD COLUMN IF NOT EXISTS ai_uncertain_calls BIGINT NOT NULL DEFAULT 0`,
		`ALTER TABLE okwhip_customer_audit_runs ADD COLUMN IF NOT EXISTS ai_uncertain_tokens BIGINT NOT NULL DEFAULT 0`,
		`ALTER TABLE okwhip_customer_audit_runs ADD COLUMN IF NOT EXISTS ai_paused BOOLEAN NOT NULL DEFAULT FALSE`,
		// The frozen id list of a run: rows that later leave the scope or are
		// deleted are counted as drifted instead of silently disappearing.
		`CREATE TABLE IF NOT EXISTS okwhip_customer_audit_scope (
 run_id BIGINT NOT NULL REFERENCES okwhip_customer_audit_runs(id), kind TEXT NOT NULL, entity_id BIGINT NOT NULL,
 PRIMARY KEY(run_id,kind,entity_id))`,
		`CREATE INDEX IF NOT EXISTS okwhip_customer_audit_findings_run ON okwhip_customer_audit_findings(run_id,status,class,id)`,
		`CREATE TABLE IF NOT EXISTS okwhip_customer_audit_actions (
 id BIGSERIAL PRIMARY KEY, finding_id BIGINT NOT NULL REFERENCES okwhip_customer_audit_findings(id),
 policy_version TEXT NOT NULL, decision TEXT NOT NULL, kind TEXT NOT NULL, canonical_id BIGINT NOT NULL,
 members JSONB NOT NULL, before JSONB NOT NULL, state TEXT NOT NULL, actor_id BIGINT NOT NULL,
 idempotency_key TEXT NOT NULL, input_hash TEXT NOT NULL, undo_actor_id BIGINT NOT NULL DEFAULT 0,
 undo_key TEXT NOT NULL DEFAULT '', created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL,
 UNIQUE(actor_id,idempotency_key), CHECK(decision IN ('archive','link','dismiss')),
 CHECK(state IN ('applied','undone')))`,
		`CREATE UNIQUE INDEX IF NOT EXISTS okwhip_customer_audit_actions_undo ON okwhip_customer_audit_actions(undo_actor_id,undo_key) WHERE undo_key<>''`,
		// One active logical archive per entity; undo keeps the row inactive.
		`CREATE TABLE IF NOT EXISTS okwhip_customer_audit_archive (
 id BIGSERIAL PRIMARY KEY, kind TEXT NOT NULL, entity_id BIGINT NOT NULL, canonical_id BIGINT NOT NULL,
 action_id BIGINT NOT NULL REFERENCES okwhip_customer_audit_actions(id), active BOOLEAN NOT NULL DEFAULT TRUE,
 created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL, CHECK(entity_id<>canonical_id))`,
		`CREATE UNIQUE INDEX IF NOT EXISTS okwhip_customer_audit_archive_active ON okwhip_customer_audit_archive(kind,entity_id) WHERE active`,
		`CREATE TABLE IF NOT EXISTS okwhip_customer_audit_log (
 id BIGSERIAL PRIMARY KEY, action TEXT NOT NULL, actor_id BIGINT NOT NULL, subject_id BIGINT NOT NULL,
 detail JSONB NOT NULL, created_at BIGINT NOT NULL)`,
	}
}
