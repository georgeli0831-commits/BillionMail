# BM1 after BM0.1 — integration validation

Date: 2026-11-28. Go 1.26.0, darwin/arm64; Docker 29.8.2, Linux ARM64.

BM0.1 PR #3 merged into `okwhip/main` at
`3e7d64fcf1e6a1b2c4856428a606c0be302ea0a3`. BM1 then merged that main at
`b826a1d5ffd9dacb628bfc88a2bb7453ad2ff17a`. The only merge conflict was the
append-only `OKWHIP-CHANGES.md`; both BM0.1 and BM1 notices were retained.
No other production changes were introduced by this integration.

The unconditional `Active == 0` rejection remains in `AddContactToGroup`, before
returning an existing contact. BM1's flag remains off by default. The original
standalone evidence in `BM1-VALIDATION.md` predates this integration; the commands
below validate the combined source instead.

## Build, static analysis and complete test run

Executed from `core/` against the integration commit:

```sh
go build ./...
go vet ./...
BM1_TEST_POSTGRES=true BM01_TEST_POSTGRES=true go test ./... -count=1 -json
```

Build and vet both returned exit 0, with no stdout/stderr. The full test run
returned exit 0: **55 passing test events including subtests**, five test
packages passed, zero failure events. Its one intentional outer-run skip is
`TestUnsubscribeUnitFixture`, the subprocess-only driver entry point; its
parent `TestUnsubscribeBothContactPaths` actually invokes that entry point in
separate subprocesses, and all four specified/automatic and flag-off/on cases
passed. No PostgreSQL/HTTP integration fixture was skipped.

Both real PostgreSQL fixtures were enabled simultaneously. The run includes:

- BM1 legacy single/batch response bytes with the flag off, opt-in identifiers,
  per-recipient variables, whole-list validation, and forty concurrent same-ID
  requests producing one queue insertion. Existing and automatic contact/group
  creation races remain covered by the HTTP fixture.
- BM0.1 single-send and batch-send refusal in specified and automatic groups,
  with the BM1 flag absent and true. Refused recipients create no queue rows or
  status mutations; mixed batches queue only permitted recipients.
- Normal and newly created recipients, group-local rather than global opt-outs,
  idempotency key/window scope, and rollback when mapping persistence fails.

All database data and HTTP requests are synthetic. Only the official
`postgres:17.4-alpine` fixture ran, bound to `127.0.0.1:25439`; no sender worker
or SMTP service was started. Every test removed its temporary schema.

## Original Dockerfile image

The original `Dockerfiles/core/Dockerfile` consumes a prebuilt binary. A temporary
context contained a newly built binary, the five original core asset directories,
and the original helper/config files named by that Dockerfile. No Dockerfile or
compose change was made.

```sh
# core directory; BM1_CONTEXT is the task-only temporary staging directory:
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -buildvcs=false -o "$BM1_CONTEXT/core/billionmail-arm64" .
# repository root:
docker build --platform linux/arm64 --build-arg TARGETARCH=arm64 -f Dockerfiles/core/Dockerfile -t billionmail-core:okwhip-bm1-integrated-20261128 "$BM1_CONTEXT"
```

Both commands passed. Docker's final output:

```text
#18 exporting manifest list sha256:4167a653ab1e4936cbedfb073ea06c807f4be35d5d6c3b9248c760f480d13657 done
#18 naming to docker.io/library/billionmail-core:okwhip-bm1-integrated-20261128 done
#18 unpacking to docker.io/library/billionmail-core:okwhip-bm1-integrated-20261128 0.7s done
#18 DONE 2.6s
```

Image ID: `sha256:4167a653ab1e4936cbedfb073ea06c807f4be35d5d6c3b9248c760f480d13657`.
Source binary and binary extracted from the **never-started** inspection
container both have SHA-256:
`39e6e37037e67a99fe4665a5d8ad180c0cfce4512068731fa4c618e15bbe3b69`.

The inspection container and temporary context were removed. The task-only
PostgreSQL container and its image-created anonymous volume were removed and
their absence verified. The unrelated existing container was left running.
No generated binary, database or environment file is committed.

## Limits

This verifies BM1 integrated with BM0.1 locally. It does not claim GitHub CI or
a deployed runtime. BM4's inherited IP-whitelist database-error behavior remains
to be repaired before enabled production use. No real email, deployment,
credential change or official upstream push occurred.
