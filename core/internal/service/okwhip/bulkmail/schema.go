package bulkmail

func SchemaStatements() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS okwhip_bulk_mail_reviews (
 id BIGSERIAL PRIMARY KEY, batch_id BIGINT REFERENCES okwhip_customer_batches(id),
 created_at BIGINT NOT NULL, created_by BIGINT NOT NULL, status TEXT NOT NULL DEFAULT 'pending_review',
 recipient_count INTEGER NOT NULL CHECK(recipient_count BETWEEN 1 AND 50),
 idempotency_key TEXT NOT NULL, input_hash TEXT NOT NULL, snapshot JSONB NOT NULL,
 UNIQUE(created_by,idempotency_key), CHECK(status='pending_review'))`,
		`ALTER TABLE okwhip_bulk_mail_reviews ALTER COLUMN batch_id DROP NOT NULL`,
		`CREATE INDEX IF NOT EXISTS okwhip_bulk_mail_reviews_batch
 ON okwhip_bulk_mail_reviews(batch_id,id DESC)`,
	}
}
