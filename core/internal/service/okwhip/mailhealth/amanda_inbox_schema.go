package mailhealth

// Also upgrades inbox rows created before incremental scans were introduced.
const amandaInboxCursorSchema = `ALTER TABLE okwhip_amanda_inbox
 ADD COLUMN IF NOT EXISTS uid_validity BIGINT NOT NULL DEFAULT 0 CHECK(uid_validity BETWEEN 0 AND 4294967295),
 ADD COLUMN IF NOT EXISTS last_uid BIGINT NOT NULL DEFAULT 0 CHECK(last_uid BETWEEN 0 AND 4294967295),
 ADD COLUMN IF NOT EXISTS backlog BOOLEAN NOT NULL DEFAULT false,
 ADD COLUMN IF NOT EXISTS optout_before BIGINT NOT NULL DEFAULT 9223372036854775807 CHECK(optout_before>=0),
 ADD COLUMN IF NOT EXISTS ali_history_uid BIGINT NOT NULL DEFAULT 0 CHECK(ali_history_uid BETWEEN 0 AND 4294967295),
 ADD COLUMN IF NOT EXISTS ali_history_done BOOLEAN NOT NULL DEFAULT false,
 ADD COLUMN IF NOT EXISTS unmatched_count BIGINT NOT NULL DEFAULT 0 CHECK(unmatched_count>=0)`
