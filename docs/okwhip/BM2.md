# BM2 signed API-mail webhooks

BM2 adds durable outbound callbacks to the BillionMail v4.9 fork. The original
frontend, menus, templates, page assets and mail-stack definitions are retained.
This change does not deploy or enable the feature and does not send email.

## Configuration

Only literal `BILLIONMAIL_OKWHIP_BM2_ENABLED=true` enables BM2. Missing, empty,
`false` and every other value leave it disabled: no BM2 worker, configuration DNS
lookup or BM2 table write is performed. BM2's schema initialization also returns
without SQL while disabled. Existing API responses keep their prior contract.

Enabled startup requires:

| Variable | Requirement |
| --- | --- |
| `BILLIONMAIL_OKWHIP_WEBHOOK_URL` | HTTPS URL with a public destination; no userinfo, fragment or redirects |
| `BILLIONMAIL_OKWHIP_WEBHOOK_SECRET` | At least 32 UTF-8 bytes, supplied through the deployment environment |
| `BILLIONMAIL_OKWHIP_WEBHOOK_EVENTS` | Optional comma list of `sent,deferred,bounced,unsubscribed`; absent means all four; empty or unknown values fail startup |

Configuration is validated before database jobs or parsing start. Migration or
reference reconciliation failures prevent API startup. The shared error path
also propagates an enabled BM1 migration failure when BM4 is disabled. Configure every parser,
API and callback replica consistently. There is no permissive production
transport, private-address override or UI configuration route.

## Event ownership

Delivery sources preserve each first observed Postfix queue/status/DSN tuple
before upstream collapses delivery statistics or advances its parser watermark.
The durable resolver uses the queue-to-RFC-Message-ID mappings, an exact
recipient match and one unique API-log reference. It permits late association
for 24 hours after first capture; unresolved sources then become terminal expiry
markers and count toward the expiry metric. It never chooses a recent email or
an ambiguous owner. Queue-time and pre-template-deletion snapshots retain API
ownership after upstream API logs are deleted. BM1's optional external-ID column
is not required.

An actual contact/group nonzero-to-zero transition creates one `unsubscribed`
source for every linked API template. Repeating zero-to-zero creates none;
resubscription followed by another opt-out creates a new transition. Groups
without an API-template association create none. For these group-level events,
`log_id`, `message_id` and `external_id` are null, with `api_template_id` and
`group_id` added. The receiver suppresses by recipient. No historical message is
assigned as an artificial owner.

The v1 events are `sent`, `deferred`, `bounced` and `unsubscribed`. `complained`
is reserved and rejected in the configured list; there is no production source
for it in this baseline. Campaign-delivery callbacks, opens and clicks are not
added. Original BillionMail features are not removed by these callback limits.

## Delivery and retention

Each event has a UUID v4 and one immutable UTF-8 JSON body. The request headers
are `X-Okwhip-Event-Id` and `X-Okwhip-Signature: t=<unix>,v1=<hex>`. The HMAC is
SHA-256 over `<t>.<exact raw body>`; retries refresh the timestamp and signature
while keeping the event ID and body. Receivers should enforce a 300-second
timestamp window, constant-time comparison and event-ID deduplication. No email body,
contact attributes, API key or callback secret enters the payload.

Outbox row locks use `FOR UPDATE SKIP LOCKED` through the bounded request and
result commit. The POST limit is 10 seconds with additional transaction time for
persisting its result. Any 2xx response headers acknowledge delivery without
reading a response body. Other results retry from one minute, doubling to a
one-hour cap with bounded jitter, until 24 hours after outbox creation. They then
become dead. Normal competing workers do not send the same locked row, but a
crash after receiver acceptance can replay it: delivery is at least once.

Delivered outbox bodies expire after 30 days and dead bodies after 90 days.
Independent source/event dedupe markers survive payload deletion; replay cannot
recreate a delivered event. Pending association facts are retained through their
deadline. Store metrics expose pending, unresolved, expired and dead counts to
internal callers without adding a public endpoint.

The dedicated HTTP client rejects unsuitable IPv4/IPv6 answers at startup and
again before each connection, then dials the validated literal address. It keeps
the original TLS hostname and normal certificate verification, bypasses ambient
proxies, disables redirects and connection/HTTP2 reuse, and bounds DNS, dialing,
TLS, response headers and total request time. Errors stored in the outbox are
safe status categories rather than peer response bodies or secret-bearing URLs.

## Verification and limits

Run from `core/` with a disposable loopback PostgreSQL fixture:

```sh
BM1_TEST_POSTGRES=true BM01_TEST_POSTGRES=true BM4_TEST_POSTGRES=true BM2_TEST_POSTGRES=true go test ./... -count=1
go build ./...
go vet ./...
```

The tests use synthetic contacts, API keys, callbacks and credentials. Production
SMTP and the mail-stack entrypoint are never started. Internal resolver/dialer
test seams cannot be selected through production environment variables.

See [capture hooks](BM2-CAPTURE.md), [storage](BM2-STORAGE.md),
[delivery](BM2-DELIVERY.md), [approved plan](BM2-PLAN.md) and
[integrated validation](BM2-VALIDATION.md).

Completeness applies to observations durably captured from activation forward.
It cannot reconstruct arbitrary rotated/offline raw logs, states overwritten
before activation or contact mutations performed by external SQL. Exact-recipient
mismatches remain unresolved rather than using unsafe localpart case folding.

Before operational activation, monitor durable capture errors and parser
watermark age. A BM2 capture write failure deliberately stops both legacy
statistics updates and watermark advancement. Restore storage and verify parser
progress against still-available raw logs; do not manually advance the watermark
or claim recovery of already rotated history. Alert configuration is a deployment
runbook requirement, not a monitoring service implemented by this change.
