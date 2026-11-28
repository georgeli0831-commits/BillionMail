# BM2 delivery implementation

Date: 2026-11-29. This change implements the approved BM2 contract; it does not
enable the feature, configure a real callback, start SMTP or deploy BillionMail.

## Activation and startup

Only `BILLIONMAIL_OKWHIP_BM2_ENABLED=true` enables BM2. All other values take the
off path before reading URL, secret or events, resolving DNS, constructing an
HTTP sender, reconciling references or starting workers. Existing initialization
may create the idempotent BM2 tables while off; capture and delivery writes remain
guarded. There is no complaint collector.

Enabled startup requires an HTTPS URL, a secret containing at least 32 UTF-8
bytes and a valid event list. Absent `BILLIONMAIL_OKWHIP_WEBHOOK_EVENTS` means
`sent,deferred,bounced,unsubscribed`; an empty list/entry, unknown event or reserved
`complained` fails startup. URL/secret/event errors contain categories only.
Configuration stays in environment variables; no API exposes the secret.

`core/internal/cmd/cmd.go` validates configuration before database jobs and
parsing. It starts BM2 after successful `InitDatabase`, reconciles API references
before starting loops and arranges cancellation on command context or process
termination. Two delivery loops plus one serial resolution/cleanup loop use at
most three BM2 database connections per process. Database operations are bounded;
shutdown cancels pending HTTP/transactions and waits at most 12 seconds.

## HTTPS boundary

`config.go` rejects userinfo, fragments, invalid hosts/ports and IPv6 zones. It
validates every startup DNS answer after IPv4 unmapping. Public-address checks
deny private, loopback, link-local, unspecified, multicast, IANA special-use and
metadata addresses, including mapped IPv4 and transition ranges. IPv6 is limited
to ordinary global unicast space with conservative special-use exclusions.

The dedicated `transport.go` resolves and validates all answers again for each
new connection, then dials a verified literal IP without a second hostname
lookup. Request Host and TLS ServerName retain the configured name; certificate
verification stays enabled. Production always builds this guarded sender.
Resolver/dialer/sender injection is confined to package-internal test seams;
there is no environment override for private callbacks.

The transport ignores environment proxies, has no TLS dialer override and never
follows redirects. Empty `TLSNextProto`, disabled HTTP/2 attempts, HTTP/1.1-only
ALPN and disabled keepalives prevent HTTP/2 coalescing and connection reuse.
DNS, dial, TLS and response-header bounds fit inside the 10-second POST deadline;
response headers are limited to 32 KiB. Automatic compression is disabled.

Any 2xx response acknowledges delivery at headers. Bodies are closed without
reading or draining them. Redirects and other statuses retry. Errors persisted
by delivery contain only fixed categories or numeric HTTP statuses, far below
the 500-character limit; they omit request data, destination query strings,
secrets and response bodies.

## Bytes, signatures and retries

The resolver serializes one immutable event and persists its exact UTF-8 bytes
beside its JSONB view. Delivery posts those stored bytes directly, with
`Content-Type: application/json; charset=utf-8`. Each attempt gets a fresh
Unix-second timestamp, signing `decimal(t) + "." + body_utf8` with HMAC-SHA256.
The lowercase hex digest is sent as `X-Okwhip-Signature: t=...,v1=...`, alongside
the stable `X-Okwhip-Event-Id`. No serialization or compression follows signing.

`Store.WithDueOutbox` holds a `FOR UPDATE SKIP LOCKED` row lock through the POST
and result update/commit. Its 15-second transaction budget reserves time to
commit after a 10-second HTTP timeout. Normal HTTP failures increment attempts
and persist backoff; process/parent cancellation rolls back. Backoff starts at
one minute, doubles to a one-hour cap and applies 0.9–1.1 jitter, still capped at
one hour. A retry is never scheduled after the event's creation plus 24 hours;
once that deadline arrives it becomes dead without another request. This outbox
deadline is separate from the source inbox's 24-hour association deadline.

Receiver acceptance followed by a failed database commit may repeat delivery
with the same event ID and body. This is at-least-once delivery. Receivers must
reject clock skew beyond 300 seconds, compare MACs in constant time and dedupe
event IDs. Local receiver fixtures exercise those requirements; this PR adds no
receiving API. Cleanup removes delivered payloads after 30 days and dead payloads
after 90 days in bounded batches, preserving the independent event registry.

## Local verification

The delivery test scope uses synthetic identifiers, a local HTTP/TLS receiver and
isolated schemas in an opt-in local PostgreSQL fixture. No real callback, SMTP,
API key or recipient is used. New files stay below 300 lines.

Focused command from `core/`:

```sh
BM2_TEST_POSTGRES=true go test ./internal/service/okwhip/webhook \
  -run '^TestBM2(Delivery|Runtime|Config|Rejects|Signature|Receiver|Transport)' \
  -count=1 -timeout=60s
```

Coverage includes UTF-8 secret byte length; disabled configuration with zero
further reads/DNS/factories/database calls; invalid enabled configuration; all
DNS answers including mixed/mapped/private/metadata cases; DNS rebinding; real
TLS name verification; original Host/SNI; environment-proxy exclusion; HTTP/1
requests over two distinct actual TLS connections; redirects; large 2xx bodies;
response-header caps; an independently generated HMAC vector; changed-body and
replay rejection; exact bytea-to-request bytes; fresh retry timestamps; bounded
jitter, deadlines and error categories; cancellation; runtime shutdown; two
PostgreSQL workers/one request; and acceptance followed by a rolled-back database
transaction reusing the same ID/body. A real 10-second stalled local HTTP request
also verifies that its timeout persists one retry through PostgreSQL.

Full Go tests/build/vet and original Dockerfile image validation are documented
separately by the integration owner.

Focused verification on Go 1.26.0:

```text
BM2_TEST_POSTGRES=true go test -race ./internal/service/okwhip/webhook \
  -run '^TestBM2(Delivery|Runtime|Config|Rejects|Signature|Receiver|Transport)' \
  -count=1 -timeout=60s
ok  billionmail-core/internal/service/okwhip/webhook  12.850s

go test ./internal/cmd -run '^$'
?   billionmail-core/internal/cmd  [no test files]
```

The actual stalled-HTTP timeout regression separately passed in 10.12 seconds.
A temporary Go overlay restoring only the previous 10-second transaction budget
made that same regression fail after 10.13 seconds with a rolled-back
transaction. This demonstrates the commit-margin requirement using real HTTP
and PostgreSQL rather than an immediate mocked timeout. Shared source was not
modified for the comparison. `git diff --check` also passed.

## Primary references

- [Go 1.26 Transport](https://pkg.go.dev/net/http@go1.26.0#Transport): connection,
  protocol, proxy, TLS and timeout controls.
- [Go 1.26 Client](https://pkg.go.dev/net/http@go1.26.0#Client): redirect handling,
  including the response returned by `ErrUseLastResponse`.
- [Go 1.26 LookupNetIP](https://pkg.go.dev/net@go1.26.0#Resolver.LookupNetIP).
- [Go 1.26 netip classification](https://pkg.go.dev/net/netip@go1.26.0#Addr.IsGlobalUnicast):
  global-unicast classification alone also accepts private space.
- [IANA IPv4 special-use registry](https://www.iana.org/assignments/iana-ipv4-special-registry/)
  and [IPv6 registry](https://www.iana.org/assignments/iana-ipv6-special-registry/).
