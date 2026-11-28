# BM0/BM1 local validation — 2026-11-28

Base: upstream v4.9 (`8050523d2786cde0204736eaadd0d540b73e761a`). All validation
uses the local BM0/BM1 working tree. No fork remote, production deployment,
SMTP transport, real recipients or real business data was used.

## Baseline evidence and fixes

Before baseline fixes, `go build ./...` required module-file updates for the
gRPC packages already imported by upstream source. A temporary modfile retained
all existing versions, using gRPC 1.71.0 and the matching entries already in
upstream `go.sum`. With that corrected, the original `run_dev.go` and `main.go`
declared two `main` functions, so the default build failed.

After the baseline module declaration and developer-launcher build tag, default
`go build ./...` passed. `go vet ./...` then identified the three pre-existing
printf issues approved in BM0; after those narrow format fixes it passed.
No `go.sum` changes or dependency-version upgrades were required.

BM0 commit `e9d56efeb4f501b4af4ade02b05dfd95c9415922` was also checked
in a clean detached worktree containing no BM1 code: both default build and vet
returned exit 0, and that isolated worktree remained clean.

## Go and API checks

Runtime: Go 1.26.0, darwin/arm64. Docker client and existing daemon: 29.8.2,
linux/aarch64. Task caches were isolated from source control.

- `go build ./...`: passed.
- `go vet ./...`: passed.
- `BM1_TEST_POSTGRES=true go test ./... -count=1`: passed.
- Final all-package JSON run: 41 passing test events (including upstream subtests), 13 BM1 tests, zero failures.
- Focused service/HTTP/controller packages repeated three times: passed. Independent review repeated all 13 BM1 tests plus fresh build/vet successfully.
- Default-off single/batch success responses match expected v4.9 response bytes;
  off-mode single calls ignore object, array, number and null external IDs.
  Those requests run against the original table schema before BM1 DDL is applied.
- Enabled mode rejects non-string and explicit empty external IDs, returns
  identifier objects and null IDs when omitted, and reports duplicate code 1006.
- New send-many validation rejects invalid complete lists before queueing, and
  refuses 101 items. A failed inactive contact does not block adjacent items.
- The actual HTTP handlers use the shared single-send key, IP, email-template
  and contact path. Test rows preserve different recipient variables. Disabling
  BM1 returns actual HTTP 404 for send-many.
- Real PostgreSQL tests verify 40 concurrent requests through independent
  database handles produce one queue record, preserve key/window scope and
  roll back queue insertion when mapping persistence fails.
- Actual HTTP tests also launch 40 same-ID requests for a previously nonexistent
  contact in an existing group, then repeat for a newly created API-specific
  group. Fixture triggers delay contact/group insertion to force collisions;
  each case has one successful queue result and duplicate 1006 responses.

PostgreSQL is the official 17.4-alpine image, used in the task-only container
`okwhip-bm1-pg-local-test` at `127.0.0.1:25439`, without a named data volume.
Every integration test removed its uniquely named fixture schema. After the
independent reviewer and final all-package run finished, the task container and
its image-created anonymous PostgreSQL volume were removed and their absence
was verified. No other containers or volumes were changed.

## Image evidence

The current source was cross-compiled using:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o billionmail-arm64 .
```

The original `Dockerfiles/core/Dockerfile` was built with `TARGETARCH=arm64`
against a temporary staging context containing that new binary and only the
upstream runtime resources/helper scripts. Compose has no `core` build target;
the explicit Dockerfile build succeeded.

- Test image: `billionmail-core:okwhip-bm1-local-20261128-2130`.
- Image ID: `sha256:b6a43670189eed86b429565f66e4942bf4f510857cce44f758bf4bc811f04807`.
- Source and image binary SHA-256 both:
  `1c7ea7ba51a83ade9bd00b215b279b513064e2dcae1b29b849ad52109a9c5fe2`.
- Binary is a static Linux ARM64 ELF. The build host's absolute user path is
  absent. No production Go source changed after that binary was built.
- Image verification used a created-but-never-started container to extract the
  binary; that inspection container was removed. Its entrypoint, supervisor,
  mail stack and SMTP services were never run.

The binary, staging directory, caches, image and database are test artifacts;
none is a source-control deliverable or a production deployment.
