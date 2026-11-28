# BM2 signed webhook plan

Date: 2026-11-29. **Design draft; no implementation or worker is enabled.**
Base: `6f9f6653cb97889da7965c2c79fd140011f9b31a`. The contract is BM2 in
`n2o-site/docs/BILLIONMAIL-FORK-TASKS.md` at `2e758bc` (PR107).
The event-semantic and template-association decisions below are agreed.
Implementation belongs to a separate PR; this document enables no worker.

## Scope and activation

- Delivery v1 has API-owned `sent`, `deferred`, `bounced`; opt-outs use the
  agreed contact/group-level `unsubscribed` event. `complained` is reserved and
  excluded from v1. No campaign delivery events, open/click tracking, new
  recipient-facing UI or SMTP path.
- `BILLIONMAIL_OKWHIP_BM2_ENABLED` defaults off; only literal `true` enables it.
  Off starts no capture/delivery/cleanup worker and performs no BM2 table writes
  beyond the contract's idempotent `CREATE TABLE IF NOT EXISTS` initialization.
  Existing BM1 flags and v4.9 responses remain unchanged.
- Enabled startup validates URL, secret and events before starting workers.
  URL/secret missing, invalid URL/DNS result, secret under 32 UTF-8 bytes or an
  invalid configured event list is a startup error. An absent events variable
  uses the four-event default `sent,deferred,bounced,unsubscribed`; empty, unknown
  or reserved `complained` entries are errors. Configuration
  remains env-only; the secret is never stored in a payload, API or log.

## Verified source facts and proposed capture hooks

| Event/fact | Existing source and time | Proposed observation |
| --- | --- | --- |
| `sent`, `deferred`, `bounced` | Parser `MailSendRecord.Status`, `LogTimeMillis`, `Recipient`, `Dsn`, `Description`; current send-stat row uses `postfix_message_id` as its primary key | Capture **each parsed record before** the per-postfix latest-record collapse in `AnalysisAndSaveToDatabase`; select only the three literal statuses |
| Message association | `MailMessageID` maps Postfix queue ID to RFC message ID; `mailstat_message_ids` stores the current mapping | Persist mapping facts together with delivery facts, before the existing parser watermark can advance |
| `unsubscribed` | Actual contact transition to `active=0`; existing public unsubscribe controllers write `unsubscribe_records.unsubscribe_time` in seconds | Capture an actual old-active/nonzero → 0 transition in the same contact-write transaction; repeated clicks without a transition do not create a new event. Log/message/external IDs are null; capture `api_template_id`, `group_id` and recipient without guessing a message |

Sources: [`maillog_stat.go`](../../core/internal/service/maillog_stat/maillog_stat.go),
[`stat DDL`](../../core/internal/service/database_initialization/maillog_stat.go),
[`API/contact/opt-out DDL`](../../core/internal/service/database_initialization/batch_mail.go),
[`Unsubscribe`](../../core/internal/controller/batch_mail/batch_mail_v1_unsubscribe.go),
[`UnsubscribeNew`](../../core/internal/controller/batch_mail/batch_mail_v1_unsubscribe_new.go),
[`contact writes`](../../core/internal/service/contact/contact.go).

The send-stat table is **not append-only**: it upserts the latest state per
Postfix ID, has no serial event ID and can overwrite deferred with sent between
polls. A timestamp high-water mark also misses late source insertion or late
association. The proposed source is therefore a new immutable
`okwhip_webhook_source` inbox, not an ID/time cursor over that stat table.

Enabled parser flow: collect delivery and mapping facts before collapse →
transactionally insert immutable facts with unique source keys → commit → only
then allow the existing raw-log watermark to advance. If capture fails, return
the failure without advancing it. Replay after a crash hits the same source
keys. No "hook after the latest-stat write" claim is made.

Raw logs rotate and have finite retention; this design can preserve events
**successfully captured from activation onward**. It cannot reconstruct arbitrary
offline/rotated history or intermediate states already overwritten in old stats.

## API ownership and durable resolution

Normal association is RFC Message-ID equality:
`api_mail_logs.message_id` → `mailstat_message_ids.message_id` →
`postfix_message_id` → delivery source. These stored RFC IDs normally
have no surrounding angle brackets. A Postfix queue ID is not a message ID.
Require the API log's recipient to match the source recipient; ambiguous matches
remain unresolved with a bounded diagnostic rather than guessing or fan-out.
Retry association until 24 hours after the source was first durably captured.
Only a resolved log ID permits emission; expire unresolved items transactionally
after that deadline, increment a metric once and retain a compact dedupe marker.
Do not later reopen their deadline on replay or invent a recipient/log match.

API message IDs have an index, not a uniqueness guarantee. Campaign
`recipient_info` rows do not establish API ownership. A missing association stays
in the source inbox for later resolution; observing a higher source ID does not
acknowledge or discard it. Persist its state/attempt scheduling across restarts
and apply the explicit 24-hour unresolved deadline above.
Once complete mapping/reference reconciliation proves a source is not API-owned,
acknowledge it as out of scope without producing an event. All participating API,
parser and webhook replicas must use the same enabled configuration; mixed
on/off writers are not claimed to provide complete capture.

Keep the necessary API log identifiers in `okwhip_webhook_api_refs` at queue
insertion in the same transaction, including the BM1 store and legacy single/
batch paths. This preserves attribution when an API template and its logs are
later deleted. Enabled startup reconciles existing API logs; the delete
transaction also snapshots any uncaptured refs before removing them. References
contain only log ID, RFC message ID, recipient and nullable external ID, plus
the group/template association needed for resolution; no body/attribs/key.

BM1 can be off while BM2 is on: its `external_id` column may not exist at all.
Detect that schema capability once and use a query that returns SQL NULL when
absent; do not blindly select the missing column or require BM1 to be enabled.

Candidate hooks: legacy
[`single insertion`](../../core/internal/controller/batch_mail/batch_mail_v1_api_mail_send.go),
[`batch insertion`](../../core/internal/controller/batch_mail/batch_mail_v1_api_mail_batch_send.go),
[`BM1 insertion`](../../core/internal/service/okwhip/postgres.go), and
[`template deletion`](../../core/internal/controller/batch_mail/batch_mail_v1_api_templates_delete.go).
The implementation PR will list the final exact upstream edits for these hooks.

## Persisted progress, dedupe and outbox transaction

- Delivery inbox/event dedupe is the agreed `queue_id + status (+ dsn status)`
  tuple, not event time or diagnostic text. Repeated observations/restarts reuse
  it; the first persisted occurrence remains stable. Mapping facts use queue/RFC
  ID identity. Contact observations use contact/group transition generation,
  rather than only contact ID/email, with the resolved template association.
  This is queue-state semantics, not a claim of one event for every SMTP log line.
- The cursor is persisted **per-source processing state/acknowledgment**, with
  unresolved rows remaining pending. Do not use `MAX(serial_id)` as a commit-order
  watermark: a lower sequence ID can commit after a higher one. Claim pending
  rows by state and retain unresolved work until its explicit deadline; do not
  permanently skip lower IDs after a high-water scan.
- A resolver locks a source item, verifies API ownership and inserts one event
  registry row plus one outbox row, then acknowledges the source **in one DB
  transaction**. Unique source/dedupe keys make restart and concurrent resolvers
  safe. Commit failure acknowledges nothing. Unresolved source facts are not
  removed early merely because their mapping is absent; expiration after 24
  hours is an explicit terminal state, counted without inventing an event.
- `okwhip_webhook_events` retains the stable UUIDv4 `event_id` and dedupe key
  independently of outbox cleanup, preventing an old source replay from creating
  a fresh event ID after a delivered payload has expired. Keep only identifiers/
  hashes required for dedupe there; payload retention follows the contract.
- `okwhip_webhook_outbox` has all contract columns and unique `event_id`/
  `dedupe_key`, plus immutable `body_utf8` bytes. Serialize the fixed event once,
  store its JSONB view and exact UTF-8 bytes atomically, and sign/send those bytes.
  Index `(status,next_attempt_at)`; store only bounded, secret-free errors.

## Delivery, retries and cleanup

Each worker begins a transaction, selects one due pending row with
`FOR UPDATE SKIP LOCKED`, and holds that row lock through its bounded POST and
the result update/commit. Another replica skips it. No expiring lease that could
allow a second concurrent request is introduced in v1. Bound concurrency and DB
connection usage; cancel requests and roll back on shutdown.

Total POST timeout is 10 seconds. Any 2xx is delivered; non-2xx, redirect, network
error and timeout retry. A 2xx header is sufficient: no response-body parsing is
required and a large 2xx body must not turn an acknowledged event into a retry.
Increment attempts for each completed attempt and set
the next time from 1 minute ×2, capped at 1 hour, with bounded jitter. Never
schedule beyond `created_at + 24h`; then mark dead. `last_error` is at most 500
characters and contains no secret, request payload or arbitrary response body.

A crash after receiver acceptance but before DB commit can resend the same
event. This is **at-least-once**, with unchanged event ID/body; it is not
exactly-once network delivery. The receiver deduplicates event IDs. A successful
two-worker test demonstrates lock exclusion, not absence of crash duplicates.

Cleanup deletes delivered outbox payloads after 30 days and dead payloads after
90 days in bounded batches. It does not erase the independent dedupe registry or
unexpired unresolved source state or expiry markers. Completed inbox/API reference
retention must not destroy a still-pending association; metrics report
pending/unresolved/expired/dead counts without
recipient data. No unlimited response-body or payload logging.

## Fixed payload and signature

The contract JSON has exactly: `schema:1`, UUIDv4 `event_id`, one of the four
v1 `type` values, RFC3339 UTC `occurred_at`, `log_id`, `message_id`, nullable
`external_id`, `recipient`, nullable `dsn:{status,diagnostic}`, and nullable
`reason`. Diagnostic is at most 500 characters; reason at most 200. Unknown
source fields stay null, not invented. Delivery source milliseconds are converted
to UTC; contact events use the captured transition time, not unrelated contact
activity timestamps. For `unsubscribed`, `log_id`, `message_id`, `external_id`
are null and the payload adds `api_template_id` and `group_id`. The receiver
matches by recipient for its per-email suppression. Delivery payloads retain
the original fields. No body, attribs, key or other contact fields.

For each attempt generate a fresh Unix-second `t`, compute lowercase hex
HMAC-SHA256 over `decimal(t) + "." + body_utf8`, and send
`X-Okwhip-Signature: t=<t>,v1=<hex>` plus
`X-Okwhip-Event-Id: <event_id>`. Do not reserialize or compress after signing.
The receiver contract rejects absolute clock skew over 300 seconds, verifies in
constant time, then dedupes event ID. Persisted event occurrence time is separate
from the fresh signature timestamp on retries.

## HTTPS connection boundary

Production construction accepts HTTPS only, rejects userinfo/fragment/zone IDs
and invalid hosts/ports, and resolves the host at startup. Validate **all** IPv4
and IPv6 answers after `Unmap`; reject loopback, private, link-local, unspecified,
multicast and explicit special-use/metadata ranges. `IsGlobalUnicast` alone is
not a public-address test. Re-resolve and validate at each new connection.

Use a dedicated `http.Transport` with `Proxy:nil`, `DialTLSContext:nil` and
`DialTLS:nil`. `DialContext` checks the configured host/port and dials only a
validated literal IP, never the hostname again. Keep request URL/Host and TLS
`ServerName` on the configured hostname, with certificate verification enabled.
Use a dedicated HTTP/1-only transport with no connection reuse in v1 so each
attempt gets the connection-time check. Explicitly disable HTTP/2 reuse; setting
a keepalive option alone is not accepted as proof. Test actual new connections
for repeated attempts.
Do not inherit environment proxies, replace the TLS dialer or follow redirects.
`CheckRedirect` returns `http.ErrUseLastResponse`; explicitly classify 3xx as
failure because that option can return a response with nil error.

Use bounded dial/TLS/header timeouts within the 10-second total, a response-header
size cap and disabled automatic compression. Ignore response bodies in v1 and
always close them without an unlimited read/drain; this also preserves the
contract's any-2xx acknowledgment rule.
No runtime URL/transport override weakens these checks.
References: Go 1.26 [Transport](https://pkg.go.dev/net/http@go1.26.0#Transport),
[Client](https://pkg.go.dev/net/http@go1.26.0#Client),
[LookupNetIP](https://pkg.go.dev/net@go1.26.0#Resolver.LookupNetIP),
[netip address classification](https://pkg.go.dev/net/netip@go1.26.0#Addr.IsGlobalUnicast).

## Local-only implementation verification

Inject a clock, resolver, dialer and HTTP sender through internal test seams.
Production always constructs the guarded sender; no env switch permits private
HTTP callbacks. A synthetic local HTTP receiver tests the worker/request bytes
through a test-only adapter; transport-policy tests separately exercise startup
and connection-time resolution, TLS name preservation and redirect rejection.
No public receiver, real callback URL or SMTP is used.

Acceptance covers the four v1 synthetic event types and rejects reserved
complaint configuration; late mapping, 24-hour unresolved expiry and deleted
API logs; absent external-ID column; two transitions in one parser batch; capture
failure before old watermark; lower-ID late commit; restart before/after outbox
commit; concurrent resolvers/workers; fixed signature vector/replay window;
timeouts/retry jitter/24h death/30-90d cleanup; DNS rebinding/mixed DNS answers/
IPv4-mapped IPv6/metadata/proxy/redirect/oversized response; and default-off
byte-identical responses with zero new worker/source/outbox writes.
Fresh Go build/vet/tests and original image validation belong to implementation,
not this docs-only PR.

## Event semantics agreed in PR106

1. Delivery follows Postfix queue-id state. Durably capture each observed state
   with `queue_id + status (+ dsn status)` dedupe, resolve through Message-ID
   mapping for up to 24 hours, and emit only after resolving a log ID. Expired
   unresolved items produce metrics, not guessed events. Use immutable capture
   from activation; current latest-stat rows cannot reconstruct overwritten
   intermediate states or arbitrary rotated history.
2. `complained` is excluded from v1 and reserved. No production writer for the
   existing complaint table was found; okwhip M7 handles reply/FBL intake. BM2
   starts no complaint poller/collector and claims no operational FBL pipeline.
3. `unsubscribed` is contact/group level, with null log/message/external IDs and
   explicit `api_template_id`/`group_id`. It is never attributed to the latest
   message. Actual application-managed active-to-zero transitions need a shared
   transactional capture helper across the enumerated public/admin/import
   writers; repeated clicks without a transition do not emit again, while
   resubscribe→unsubscribe creates a new transition generation. Arbitrary
   external SQL changes are not claimed without a separate DB-level design.

### Template association agreed in PR107

When one group explicitly matches multiple API templates, create one group-level
`unsubscribed` event for each matching template. The stable dedupe key includes
`api_template_id + group_id + contact_id + transition_generation`. Snapshot the
exact associations in the transition transaction. A group with no API-template
association emits no event. This is template/group fan-out, not one event per
historical message; all three mail identifiers remain null and the receiver
suppresses by recipient. Never select an arbitrary single template.
