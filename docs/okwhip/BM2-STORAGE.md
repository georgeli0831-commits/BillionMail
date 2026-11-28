# BM2 durable storage and resolution

This implements the approved BM2 plan and the four-event receiver contract in
`BILLIONMAIL-FORK-TASKS.md` (N2O contract PR107). The opt-in remains the literal
`BILLIONMAIL_OKWHIP_BM2_ENABLED=true`. Disabled storage entry points return before
using a database or starting a transaction; the disabled migration performs no
SQL. No production configuration or callback is enabled by this change.

## State and transaction boundaries

| Table | Purpose |
| --- | --- |
| `okwhip_webhook_source` | Immutable first delivery observation or captured group transition; pending/resolved/expired/ignored processing state |
| `okwhip_webhook_mappings` | Durable queue-ID to RFC Message-ID facts captured before the parser watermark |
| `okwhip_webhook_api_refs` | Minimal queue-time API ownership snapshot which survives API log/template deletion |
| `okwhip_webhook_contact_generations` | Generation incremented in the actual active-to-zero contact transaction |
| `okwhip_webhook_events` | Stable UUIDv4 and source hash, retained independently of payload cleanup |
| `okwhip_webhook_outbox` | Fixed JSONB view, exact UTF-8 body bytes, attempts and delivery state |

Delivery source identity hashes the queue ID, delivery status and DSN status.
Replays preserve the first observation, diagnostic, occurrence and capture
deadline. A capture batch contains both delivery and mapping facts in one
transaction; any failure rolls back all its facts and is returned to the parser.
No maximum-ID or timestamp progress cursor is used.

`ResolveBatch` claims pending source rows with `FOR UPDATE SKIP LOCKED` and
requires exactly one API-reference match for the RFC Message-ID and the exact
upstream recipient. Durable mappings and `mailstat_message_ids` both participate.
Case differences and ambiguous ownership remain pending. A mapping can arrive
later; the source expires terminally 24 hours after first capture. Replaying it
never resets that deadline or creates an event. The retained expired state is
counted once by the aggregate metrics query.

Resolving an event inserts its UUID registry row and outbox payload and marks its
source resolved in one transaction. An outbox failure rolls back the UUID and
source acknowledgement. The payload is serialized once; PostgreSQL
`convert_to(...,'UTF8')` stores those same bytes in `body_utf8` for signing and
delivery. A retained registry conflict acknowledges a historic replay without
creating a fresh event or payload.

## API references and contact transitions

Enabled queues snapshot references in the same transaction as API log insertion.
Startup reconciles existing logs. Pre-delete reconciliation locks the API
template and snapshots its remaining logs before deletion. The reconciliation
queries the `external_id` column capability once per transaction and substitutes
SQL `NULL` if BM1 has never added the column. Reference snapshots contain only
log/message/recipient/external identifiers and template/group association.

The contact helper runs before mutation while holding the contact row lock. It
checks the actual stored active value and increments its persisted generation
only for a nonzero-to-zero transition. All associated templates are snapshotted
in that transaction, including the deterministic `api_group_<template ID>` group
used by the upstream automatic-group path. Repeated inactive clicks emit
nothing; resubscription followed by another unsubscribe creates another
generation. Groups without API association emit nothing. Group events have null
log/message/external IDs and explicit template/group IDs. Their recipient uses
the contact path's canonical form; delivery matching keeps the exact upstream
recipient. Arbitrary external SQL contact changes are outside these hooks.

## Delivery locks, retention and startup errors

`WithDueOutbox` locks one due pending row with `FOR UPDATE SKIP LOCKED` and holds
the lock across the POST callback and database result commit. The transaction
allows 15 seconds; the sender's separate 10-second HTTP deadline leaves time to
persist a timeout's retry result. A parent shutdown cancellation rolls back.
This excludes ordinary concurrent workers, while a crash after receiver
acceptance can resend the same event ID and bytes.

Cleanup limits each query to a bounded batch. Delivered payloads expire after
30 days from delivery, dead payloads after 90 days from creation. Their completed
source payload fields are scrubbed in the same transaction. Expired/ignored
source tombstones and the UUID registry remain. Deleted-log references older
than 90 days are retained while any delivery association is pending, including
one whose mapping has not yet arrived. Old mapping facts are removed only when
their queue has no pending source. Metrics expose pending/unresolved/expired/dead
counts without recipient data.

BM1/BM2 migration failures now propagate through the registered initializer and
`InitDatabase`, including when BM4 is off. Existing BM4 error behavior is
preserved. Production startup does not continue after a schema failure.

## Local verification

The storage and initialization regressions use unique PostgreSQL schemas in the
opt-in synthetic local fixture (`BM2_TEST_POSTGRES=true`), and drop only their own
schemas. Default-off tests use nil database/transaction values to fail on any
unexpected database access. No Docker environment credentials, SMTP, real
callback or production data are accessed by these fixtures.

Validated with:

```sh
BM2_TEST_POSTGRES=true go test ./internal/service/okwhip/webhook ./internal/service/database_initialization -run '^TestBM2' -count=1 -v
```

The command passed both packages, including source-to-resolver raw-byte
verification, first-observation stability, batch rollback, deleted API logs,
missing/present external-ID columns, late mappings, terminal expiry, exact
recipient case, ambiguous ownership, lower-ID late commit, concurrent resolvers,
restart identity, atomic contact generations and template fan-out, cleanup
tombstones, disabled zero database work and real schema failure propagation.
Delivery/transport tests in the same package additionally passed, including the
real 10-second HTTP timeout committing a retry. Full build/vet/source-suite and
original-image verification are separate integration gates.
