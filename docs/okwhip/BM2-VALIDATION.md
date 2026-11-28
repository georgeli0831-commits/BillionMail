# BM2 integrated validation — 2026-11-29

Validated source: `78ce69be10289c2a80d4d4bf81125558506cad86`, incorporating the
approved plan on fork main `9394cb48`. The later validation-doc commit changes no
production source or assets. Go: `go1.26.0 darwin/arm64`.

## Full checks

Run from `core/`:

```sh
go build ./...
go vet ./...
BM1_TEST_POSTGRES=true BM01_TEST_POSTGRES=true BM4_TEST_POSTGRES=true BM2_TEST_POSTGRES=true go test ./... -count=1 -json
```

All three commands exited 0. The test stream contains **189 test pass events**
(including subtests), **9 passing test packages**, and **0 fail events**.
The 92 packages without tests are not counted as passed tests. Six subprocess-only
fixture entry tests intentionally skip in the outer process; their owning parent
tests actually execute and pass the isolated PostgreSQL/HTTP fixtures. No enabled
database fixture was omitted because a PostgreSQL flag was absent.

The shared disposable PostgreSQL fixture listened on loopback only; every test
used synthetic data and its own schema. The core mail service, Redis, Postfix and
SMTP stack were not started.

## Focused and independent checks

- Source capture: parser states before collapse, failure before watermark,
  replay, late mappings, both public opt-outs, admin/import/subscribe updates,
  transition generations, association fanout, API deletion and queue rollback.
- Storage: first occurrence, exact/ambiguous recipient, lower-ID late commits,
  optional BM1 column, atomic source/outbox writes, raw UTF-8 bytes, concurrency,
  terminal expiry and retained dedupe after payload cleanup.
- Delivery: independent HMAC vector, replay window, actual TLS hostname and
  certificate checks, fresh HTTP/1 connections, DNS rebinding refusal, no proxy,
  no redirects, header-only large-2xx acknowledgment, safe errors, retry and dead.
- Real local HTTP timeout: a receiver sends no headers for the full 10-second
  POST limit; PostgreSQL persists one attempt and its one-minute retry. A Go
  overlay restoring only the former 10-second transaction budget fails this same
  test with a rolled-back transaction. The current 15-second transaction budget
  leaves commit time; the test is not an immediate mocked timeout.
- Two PostgreSQL workers produce one normal delivery. Simulated failure after
  receiver acknowledgment rolls back and replays the identical event ID/body,
  with a fresh signature timestamp.
- Focused delivery/runtime/config/signature/transport `-race` tests passed.
- Independent reviewer reported Stage 1 and Stage 2 PASS, no current High/Medium
  blockers. Independent build/vet and final BM2 PostgreSQL/HTTP tests passed.
- Original frontend/public/template/resource/Docker definitions have no diff.
  All newly added Go files are under 300 lines. `git diff --check` passed.

## Original Dockerfile image

The unmodified `Dockerfiles/core/Dockerfile` was built for Linux ARM64. Build a
fresh static binary from the validated source, stage the original five core
asset directories and Docker helpers, then run:

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -buildvcs=false -o <stage>/core/billionmail-arm64 .
docker build --platform linux/arm64 --build-arg TARGETARCH=arm64 -f Dockerfiles/core/Dockerfile -t billionmail-core:okwhip-bm2-local-20261129 <stage>
```

The first command runs from `core/`; the Docker command resolves the original
Dockerfile from the repository root. The staging context contains only the fresh
binary, original assets and required Docker helpers.

- Image: `sha256:cdd32c1df3425094f1ceb8b6e0df2e914f05bafe349d6c6028a6e644c177a059`.
- Built and extracted binary SHA-256, both:
  `718169bc78fc4f2fd16d3e08d22ca4075e2f3d86bae9a9569ec3237ec67a16c8`.
- The image entrypoint was never started. A never-started inspection container
  was used only to extract the binary and was removed with its anonymous volume.
- Staging files and the PostgreSQL fixture/container volume were removed and
  their absence checked. The unrelated pre-existing service was left running.

## Scope

This is synthetic local validation, not a production deployment or an end-to-end
SMTP deliverability claim. No real callback, customer record, email, credential
rotation or production configuration change was used. BM2 remains default off.
The separately proposed Chinese UI/customer-development work is not in this PR.
