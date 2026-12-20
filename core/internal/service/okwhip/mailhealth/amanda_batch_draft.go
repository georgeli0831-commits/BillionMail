package mailhealth

// Only immutable review IDs and revision metadata are searchable. The selected
// addresses, per-recipient text and attempted positions all live in ciphertext.
const amandaBatchDraftSchema = `CREATE TABLE IF NOT EXISTS okwhip_amanda_batch_drafts (
 actor BIGINT NOT NULL CHECK(actor>0), review_ids TEXT NOT NULL,
 version BIGINT NOT NULL CHECK(version>0), updated_at BIGINT NOT NULL CHECK(updated_at>0),
 content TEXT NOT NULL, PRIMARY KEY(actor,review_ids))`
