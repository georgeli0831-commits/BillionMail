# BM1 send API extension

BM1 is off by default. Set `BILLIONMAIL_OKWHIP_BM1_ENABLED=true` in the core
process environment or in the existing mounted `.env`, then restart core to
initialize the schema and register the new route. An explicit process value wins
over the file. Other spellings or values keep the feature off. No real sending
is authorized by enabling a development build.

Off mode preserves the v4.9 single and batch send response bodies, ignores
`external_id` of any JSON type, makes no BM1 schema queries and exposes no new
send-many route. The unchanged batch API still shares one `attribs` object.

## Enabled contracts

The existing single endpoint accepts `external_id` as a string or null. Present
strings have 1–64 characters from `A-Z a-z 0-9 _ . : -`; an omitted or null
value means no deduplication. A present empty string is invalid. Existing key/IP/template/recipient errors remain
`1001`–`1005`. A successful queued record returns:

```json
{"success":true,"code":0,"msg":"Email sent successfully","data":{"log_id":42,"message_id":"opaque-message-identifier","external_id":"caller-message-identifier"}}
```

The inherited success text does not prove SMTP delivery. Without an external ID,
enabled mode returns the same identifier object with `external_id: null`.

Within seven days, another request with the same API key and external ID returns
`success:false`, `code:1006`, `msg:"duplicate external_id"` and the first identifier
object. It inserts no second queue record. A changed recipient or payload with
the same identifier still refers to the original accepted record. API key
rotation creates a different scope. Retrying after the seven-day window can
queue again; callers must not automatically retry uncertain outcomes with new
identifiers.

`POST /api/okwhip/v1/send_many` uses the same `x-api-key` header and IP policy:

```json
{"items":[{"recipient":"buyer@example.invalid","external_id":"caller-1","attribs":{"opening":"A recipient-specific opening"}}]}
```

Optional `addresser` applies to the whole request. The complete item list is
validated before any queue operation (1–100 items, plain email addresses and
required external IDs). This new JSON endpoint caps its body at 2 MiB and rejects
type coercions. The API key is taken from its header, not from the JSON body.
It returns an array of per-item `{external_id,ok,code,log_id?,message_id?,error?}`.
An unsubscribed or otherwise failed item does not stop the remaining items.

## Concurrency and failure behavior

Only SHA-256 API-key fingerprints enter `okwhip_send_ids`; never raw keys.
PostgreSQL transaction-scoped advisory locks serialize the full key/identifier
pair across core processes. Under READ COMMITTED isolation, the transaction
re-reads the previous mapping, inserts the queue record with `RETURNING id`, and
saves its identifier mapping in the same commit. A mapping/commit error does not
return accepted identifiers. There is no automatic queue or SMTP retry.

Fast duplicate reads precede contact work, but the transaction is authoritative.
No global contact/mailbox query is run while holding the advisory transaction,
which avoids consuming the connection pool with waiting duplicate requests.
Unique contact/group creation races re-read the existing helper once and retain
the opt-out check before queueing. Enabled existing-group sends also reject
inactive contacts; off mode retains the upstream behavior.

Known upstream limitation: `CheckClientIP` ignores an error from its first
whitelist-count query, so that database-error path can fail open. BM1 reuses
that policy unchanged; the integration test verifies ordinary IP rejection,
not fail-closed behavior under a broken database. Harden this in a separate
reviewed change before considering an enabled production deployment.

## Validation

From `core/`, with Go installed:

```sh
go build ./...
go vet ./...
go test ./...
go test -race ./internal/service/okwhip ./internal/controller/batch_mail
```

Optional PostgreSQL/HTTP integration tests use only a disposable local fixture:
official `postgres:17.4-alpine`, database/user `bm1_fixture`, synthetic password
`synthetic-bm1-local-only`, bound solely to `127.0.0.1:25439`. They create unique
schemas and remove those schemas after each run. Set `BM1_TEST_POSTGRES=true`
and run `go test ./internal/service/okwhip ./internal/controller/okwhip -count=1`.
Do not point these tests at a production database. The full server, background
queue workers and SMTP transport are never started by these tests.

The integration suite checks actual single/send-many HTTP handlers, key/IP and
contact checks, inactive-contact rejection, recipient-specific variables,
whole-list validation, old response bytes, ignored JSON types while off, and
40 concurrent requests for one previously nonexistent contact. A fixture trigger
delays creation to force that race. A separate real-PG test uses independent
database handles for 40 concurrent inserts, key/time scopes and rollback.

## Image build

The upstream compose service is `core-billionmail` and has no `build:` entry.
The existing `Dockerfiles/core/Dockerfile` consumes a prebuilt Linux binary and
runtime helper files; it is not a Go builder. Build the current source with
`CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o billionmail-arm64 .`
from `core/`. Use an isolated temporary staging context containing
`core/billionmail-arm64`, upstream `core/{manifest,languages,public,resource,template}`
and the files from `Dockerfiles/core/`. Build with the original Dockerfile:

```sh
docker build -f Dockerfiles/core/Dockerfile --build-arg TARGETARCH=arm64 \
  -t billionmail-core:bm1-local /absolute/path/to/the/temporary/context
```

Compare SHA-256 of the newly compiled binary and the image's
`/opt/billionmail/core/billionmail` without running its entrypoint. Do not commit
the binary, context, caches, `.env`, fixture database or credentials. This build
does not deploy or start the mail stack. A downstream source link must be
configured in the deployed admin UI before network deployment; BM1 makes no UI
changes and does not deploy a fork.
