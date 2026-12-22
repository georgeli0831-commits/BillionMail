package mailhealth

// Amanda uses a single fixed mailbox for both delivery channels. Keep an
// append-only history, independent of the existing daily allowance ledger.
const amandaPaceDDL = `CREATE TABLE IF NOT EXISTS okwhip_amanda_pacing (
 id BIGSERIAL PRIMARY KEY, actor BIGINT NOT NULL CHECK(actor>0),
 stamp BIGINT NOT NULL CHECK(stamp>0),
 interval_seconds INTEGER NOT NULL CHECK(interval_seconds BETWEEN 10 AND 600),
 resumed_through BIGINT NOT NULL CHECK(resumed_through>=0))`
