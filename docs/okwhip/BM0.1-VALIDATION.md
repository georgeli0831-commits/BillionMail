# BM0.1 — API-template group opt-out consistency

Date: 2026-11-28. Base: merged BM0 `0e0844de44ec56defe718f4f325db2ed5ffe445e`.
No feature flag, dependency, schema, transport or deployment change.

## Upstream files touched

Only `core/internal/service/contact/contact.go`: four lines reject an existing
contact whose `Active == 0` before returning it from `AddContactToGroup`.
Both API single-send and legacy batch-send call this helper. Existing errors
already produce single-send code 1003; batch-send keeps skipping refused items,
returns 1003 if all are refused, and queues only valid items in a mixed batch.
The lookup and refusal remain scoped to the requested group, not every group
containing the same email. Values 1, -1 and 2 retain their previous behavior.

## Regression evidence

The new helper test was copied into a detached **unpatched** BM0 worktree:

```text
go test ./internal/controller/batch_mail -run '^TestUnsubscribeBothContactPaths$' -count=1 -v
exit 1 (expected)
specified-group cases: inactive recipient was accepted
automatic-group cases: PASS (existing guard)
```

After this patch, with Go 1.26.0:

```text
go build ./...
exit 0, no output
go vet ./...
exit 0, no output
BM01_TEST_POSTGRES=true go test ./... -count=1 -json
exit 0
42 passing test events including subtests; 3 test packages passed; 0 failures
```

The no-I/O helper fixtures cover specified/automatic grouping with the BM1
environment flag absent and set to true, and preserve nonzero active values.
GoFrame's driver seam supplies read results; its inert `sql.DB` cannot execute
SQL against a socket or file. Separate subprocesses isolate cached ORM globals.

The HTTP fixture uses real GoFrame controllers and PostgreSQL 17.4, bound only
to loopback in a disposable schema. For both grouping paths and both flag
values it verifies refused contacts create no queue rows or status changes,
all-refused batches return 1003, and mixed batches queue only the active contact.
Normal single-send legacy success bytes are asserted with the flag off; this
does not incorrectly require legacy bytes from the later BM1 flag-on extension.
Valid/new contacts and an email opted out only in another group remain allowed.
Only queue rows are written; no sender worker or SMTP process runs.

## Original Dockerfile build

The upstream `Dockerfiles/core/Dockerfile` consumes a prebuilt binary. A temporary
staging context contained `core/billionmail-arm64`, the five unchanged core asset
directories and the unchanged helper/config files named by that Dockerfile.
Neither the Dockerfile nor compose configuration was edited.

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -buildvcs=false -o "$BM01_CONTEXT/core/billionmail-arm64" .
docker build --platform linux/arm64 -f Dockerfiles/core/Dockerfile -t billionmail-core:okwhip-bm01-local-20261128 "$BM01_CONTEXT"
```

Build passed. Image:
`sha256:84a24024d44756eef33eedba098499324926ea5af08c53c7ee1c4486cbf7a11b`.
Both the built binary and the binary copied out of the unstarted image hash to:
`8449c3a62e17aab539d59d4e7fc1093f5944ebf83402fca2bd80dfc38172c6a7`.
The image entrypoint was never started; the inspection container and temporary
build context were removed. The disposable PostgreSQL is removed after the
verification run. No production database, account or mail server was used.

## Limits

This fixes the specified opt-out inconsistency only. It does not address the
separate inherited IP-whitelist database-error behavior assigned to BM4, and
does not enable any BM1 feature or authorize production sending.
