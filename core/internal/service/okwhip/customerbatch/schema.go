// Package customerbatch stores our task metadata, never provider result content.
package customerbatch

func SchemaStatements() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS okwhip_customer_batch_days (
 id TEXT PRIMARY KEY, sequence BIGINT NOT NULL DEFAULT 0,created_at BIGINT NOT NULL,updated_at BIGINT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS okwhip_customer_batches (
 id BIGSERIAL PRIMARY KEY,batch_date TEXT NOT NULL,daily_sequence BIGINT NOT NULL,
 name TEXT NOT NULL,family TEXT NOT NULL,provider TEXT NOT NULL DEFAULT '',model TEXT NOT NULL DEFAULT '',
 operation TEXT NOT NULL,origin_kind TEXT NOT NULL,origin_id TEXT NOT NULL,
 source_name TEXT NOT NULL DEFAULT '',strategy_id BIGINT NOT NULL DEFAULT 0,
 status TEXT NOT NULL,storage_mode TEXT NOT NULL,parameters JSONB NOT NULL DEFAULT '{}'::jsonb,
 new_count INTEGER NOT NULL DEFAULT 0,reused_count INTEGER NOT NULL DEFAULT 0,
 review_count INTEGER NOT NULL DEFAULT 0,conflict_count INTEGER NOT NULL DEFAULT 0,
 failed_count INTEGER NOT NULL DEFAULT 0,result_count INTEGER NOT NULL DEFAULT 0,
 unprocessed_count INTEGER NOT NULL DEFAULT 0,cancelled_count INTEGER NOT NULL DEFAULT 0,unknown_count INTEGER NOT NULL DEFAULT 0,counts_known BOOLEAN NOT NULL DEFAULT TRUE,
 created_at BIGINT NOT NULL,updated_at BIGINT NOT NULL,
 UNIQUE(batch_date,daily_sequence),UNIQUE(origin_kind,origin_id))`,
		`ALTER TABLE okwhip_customer_batches ADD COLUMN IF NOT EXISTS unprocessed_count INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE okwhip_customer_batches ADD COLUMN IF NOT EXISTS cancelled_count INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE okwhip_customer_batches ADD COLUMN IF NOT EXISTS unknown_count INTEGER NOT NULL DEFAULT 0`,
		`CREATE INDEX IF NOT EXISTS okwhip_customer_batches_filter ON okwhip_customer_batches(batch_date,family,status,id)`,
	}
}
