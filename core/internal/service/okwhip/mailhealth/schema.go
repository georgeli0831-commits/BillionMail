// Package mailhealth reads accepted receipts, not queued recipient counts.
// Only administrative operations and authenticated feedback can change state.
package mailhealth

func SchemaStatements() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS okwhip_outreach_mailboxes (
 email TEXT PRIMARY KEY, name TEXT NOT NULL, credential TEXT NOT NULL, limits JSONB NOT NULL,
 active BOOLEAN NOT NULL, activated BIGINT NOT NULL, updated_by BIGINT NOT NULL)`,
		amandaPaceDDL,
		`CREATE TABLE IF NOT EXISTS okwhip_amanda_limits (
 id BIGSERIAL PRIMARY KEY, actor BIGINT NOT NULL CHECK(actor>0), stamp BIGINT NOT NULL,
 daily_limit INTEGER NOT NULL CHECK(daily_limit BETWEEN 0 AND 2000))`,
		`CREATE TABLE IF NOT EXISTS okwhip_amanda_groups (
 id BIGSERIAL PRIMARY KEY, actor BIGINT NOT NULL CHECK(actor>0),
 name TEXT NOT NULL CHECK(char_length(name) BETWEEN 1 AND 60),
 version BIGINT NOT NULL DEFAULT 1 CHECK(version>0))`,
		`CREATE UNIQUE INDEX IF NOT EXISTS okwhip_amanda_group_name ON okwhip_amanda_groups(actor,lower(name))`,
		`CREATE UNIQUE INDEX IF NOT EXISTS okwhip_amanda_group_owner ON okwhip_amanda_groups(actor,id)`,
		`CREATE TABLE IF NOT EXISTS okwhip_amanda_pin_sets (
 actor BIGINT PRIMARY KEY CHECK(actor>0), version BIGINT NOT NULL CHECK(version>0))`,
		`CREATE TABLE IF NOT EXISTS okwhip_amanda_group_pins (
 actor BIGINT NOT NULL REFERENCES okwhip_amanda_pin_sets(actor) ON DELETE CASCADE,
 slot SMALLINT NOT NULL CHECK(slot BETWEEN 1 AND 8), group_id BIGINT NOT NULL,
 PRIMARY KEY(actor,slot), UNIQUE(actor,group_id),
 FOREIGN KEY(actor,group_id) REFERENCES okwhip_amanda_groups(actor,id) ON DELETE CASCADE)`,
		`CREATE TABLE IF NOT EXISTS okwhip_amanda_group_members (
 group_id BIGINT NOT NULL REFERENCES okwhip_amanda_groups(id) ON DELETE CASCADE,
 email_key TEXT NOT NULL CHECK(octet_length(email_key) BETWEEN 1 AND 320),
 address TEXT NOT NULL CHECK(octet_length(address) BETWEEN 1 AND 320),
 ordinal BIGSERIAL NOT NULL, PRIMARY KEY(group_id,email_key))`,
		`CREATE TABLE IF NOT EXISTS okwhip_amanda_group_profiles (
 actor BIGINT NOT NULL CHECK(actor>0),
 email_key TEXT NOT NULL CHECK(octet_length(email_key) BETWEEN 1 AND 320),
 content TEXT NOT NULL, PRIMARY KEY(actor,email_key))`,
		`CREATE TABLE IF NOT EXISTS okwhip_outreach_deliveries (
 id BIGSERIAL PRIMARY KEY, reference TEXT UNIQUE NOT NULL, email TEXT NOT NULL, company_domain TEXT NOT NULL,
 mailbox TEXT NOT NULL REFERENCES okwhip_outreach_mailboxes(email), scheduled_at BIGINT NOT NULL, next_at BIGINT NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('sending','accepted','rejected','unknown')), sent_at BIGINT NOT NULL DEFAULT 0,
 evidence JSONB NOT NULL, actor BIGINT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS okwhip_amanda_tracking (
 token_hash CHAR(64) PRIMARY KEY, reference TEXT NOT NULL REFERENCES okwhip_outreach_deliveries(reference) ON DELETE CASCADE,
 slot SMALLINT NOT NULL CHECK(slot BETWEEN -1 AND 15), label TEXT NOT NULL CHECK(char_length(label)<=120),
 target TEXT NOT NULL CHECK(octet_length(target)<=1024 AND (slot=-1)=(target='')),
 issued_at BIGINT NOT NULL CHECK(issued_at>0), first_seen_at BIGINT NOT NULL DEFAULT 0,
 last_seen_at BIGINT NOT NULL DEFAULT 0, hits BIGINT NOT NULL DEFAULT 0, automated BIGINT NOT NULL DEFAULT 0,
 UNIQUE(reference,slot))`,
		`CREATE TABLE IF NOT EXISTS okwhip_amanda_messages (
 id BIGSERIAL PRIMARY KEY, actor BIGINT NOT NULL CHECK(actor>0),
 thread_ref TEXT NOT NULL REFERENCES okwhip_outreach_deliveries(reference),
 delivery_ref TEXT NOT NULL REFERENCES okwhip_outreach_deliveries(reference),
 direction TEXT NOT NULL CHECK(direction IN ('in','out')),
 event_key TEXT NOT NULL, stamp BIGINT NOT NULL, content TEXT NOT NULL,
 UNIQUE(actor,event_key))`,
		`CREATE INDEX IF NOT EXISTS okwhip_amanda_thread_history ON okwhip_amanda_messages(actor,thread_ref,stamp DESC,id DESC)`,
		`CREATE TABLE IF NOT EXISTS okwhip_amanda_reads (
 actor BIGINT NOT NULL CHECK(actor>0), thread_ref TEXT NOT NULL REFERENCES okwhip_outreach_deliveries(reference),
 through_id BIGINT NOT NULL CHECK(through_id>0), PRIMARY KEY(actor,thread_ref))`,
		`CREATE TABLE IF NOT EXISTS okwhip_amanda_preferences (
 actor BIGINT PRIMARY KEY CHECK(actor>0), version BIGINT NOT NULL CHECK(version>0),
 since BIGINT NOT NULL CHECK(since>0), through_id BIGINT NOT NULL CHECK(through_id>=0), content TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS okwhip_amanda_inbox (
 actor BIGINT PRIMARY KEY CHECK(actor>0), last_sync BIGINT NOT NULL DEFAULT 0, sync_error BOOLEAN NOT NULL DEFAULT false,
 next_sync BIGINT NOT NULL DEFAULT 0, draft_revision BIGINT NOT NULL DEFAULT 0)`,
		amandaInboxCursorSchema,
		amandaBatchDraftSchema,
		`CREATE TABLE IF NOT EXISTS okwhip_amanda_schedules (
 id BIGSERIAL PRIMARY KEY, actor BIGINT NOT NULL CHECK(actor>0), send_at BIGINT NOT NULL CHECK(send_at>0),
 created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('pending','running','completed','stopped','cancelled')),
 total INTEGER NOT NULL CHECK(total>0), accepted INTEGER NOT NULL DEFAULT 0 CHECK(accepted BETWEEN 0 AND total),
 payload TEXT NOT NULL, proof_hash TEXT NOT NULL UNIQUE, reason TEXT NOT NULL DEFAULT '')`,
		`CREATE INDEX IF NOT EXISTS okwhip_amanda_schedules_owner ON okwhip_amanda_schedules(actor,id DESC)`,
		`CREATE INDEX IF NOT EXISTS okwhip_amanda_schedules_due ON okwhip_amanda_schedules(send_at,id) WHERE state='pending'`,
		`CREATE TABLE IF NOT EXISTS okwhip_amanda_followups (
 actor BIGINT NOT NULL CHECK(actor>0), thread_ref TEXT NOT NULL REFERENCES okwhip_outreach_deliveries(reference),
 version BIGINT NOT NULL CHECK(version>0), due BIGINT NOT NULL CHECK(due>0), content TEXT NOT NULL,
 status TEXT NOT NULL CHECK(status IN ('open','closed','submitted')), PRIMARY KEY(actor,thread_ref))`,
		`CREATE TABLE IF NOT EXISTS okwhip_amanda_preset_queue (
 actor BIGINT NOT NULL CHECK(actor>0), message_id BIGINT NOT NULL REFERENCES okwhip_amanda_messages(id),
 version BIGINT NOT NULL CHECK(version>0), expires BIGINT NOT NULL CHECK(expires>0), PRIMARY KEY(actor,message_id))`,
		`CREATE INDEX IF NOT EXISTS okwhip_outreach_domain_time ON okwhip_outreach_deliveries(company_domain,scheduled_at DESC)`,
		`CREATE TABLE IF NOT EXISTS okwhip_mail_feedback (
 id BIGSERIAL PRIMARY KEY,line TEXT NOT NULL, reference TEXT NOT NULL,kind TEXT NOT NULL,
 mailbox TEXT NOT NULL, stamp BIGINT NOT NULL, actor BIGINT NOT NULL, UNIQUE(line,reference,kind))`,
		`ALTER TABLE okwhip_mail_feedback ADD COLUMN IF NOT EXISTS reason TEXT NOT NULL DEFAULT ''
 CHECK(reason='' OR (kind='policy_rejection' AND reason IN ('ali_frequency','ali_spam'))
 OR (kind='hard_bounce' AND reason IN ('invalid_address','invalid_domain'))
 OR (kind='soft_bounce' AND reason='needs_review'))`,
		`CREATE TABLE IF NOT EXISTS okwhip_unmatched_resend_events (
 reference TEXT NOT NULL, kind TEXT NOT NULL CHECK(kind IN ('complaint','hard_bounce','soft_bounce')),
 received_at BIGINT NOT NULL, reviewed_at BIGINT NOT NULL DEFAULT 0, reviewed_by BIGINT NOT NULL DEFAULT 0,
 matched BOOLEAN NOT NULL DEFAULT false, PRIMARY KEY(reference,kind))`,
		`CREATE TABLE IF NOT EXISTS okwhip_mail_resumes (
 line TEXT NOT NULL, mailbox TEXT NOT NULL, reason TEXT NOT NULL, actor BIGINT NOT NULL, stamp BIGINT NOT NULL,
 feedback_id BIGINT NOT NULL, audit_id BIGINT NOT NULL, PRIMARY KEY(line,mailbox,reason))`,
		`CREATE TABLE IF NOT EXISTS okwhip_amanda_compose_drafts (
 actor BIGINT NOT NULL CHECK(actor>0), channel TEXT NOT NULL CHECK(channel IN ('single','amanda')),
 version BIGINT NOT NULL CHECK(version>0), updated_at BIGINT NOT NULL CHECK(updated_at>0),
 content TEXT NOT NULL, PRIMARY KEY(actor,channel))`,
	}
}

// Use only frozen campaign identities and accepted deliveries. Historical
// test batches, transactional inquiries and unrecognized receipts are excluded.
// Workspace U2 links use their own provenance, not a fake campaign recipient.
const receipts = `WITH managed AS (
 SELECT r.task_id,r.recipient_id,r.email,c.frozen FROM okwhip_bulk_campaign_recipients r JOIN okwhip_bulk_campaigns c USING(task_id)
 UNION ALL SELECT r.task_id,r.recipient_id,r.email_norm,c.frozen FROM okwhip_bulk_ab_recipients r JOIN okwhip_bulk_ab_tasks c USING(task_id)
), sent AS (
 SELECT 'resend'::text AS line,d.provider_id AS reference,m.frozen->'sender'->>'email' AS mailbox,m.email,
 d.updated_at AS sent_at, m.task_id,m.recipient_id AS item_id FROM managed m
 JOIN okwhip_mail_https_dispatch d ON d.dispatch_key='campaign:'||m.task_id::text||':'||m.recipient_id::text
 WHERE d.state='accepted' AND d.provider_id<>''
 UNION ALL SELECT 'outreach',reference,mailbox,email,sent_at,id,id FROM okwhip_outreach_deliveries WHERE state='accepted'
) `
