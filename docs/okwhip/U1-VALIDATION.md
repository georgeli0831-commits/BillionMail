# U1 integrated validation — 2026-11-29

Scope: original Chinese console plus global email/domain suppression. No
production deployment, actual customer migration, real SMTP, external AI,
WhatsApp account or MCP connection is part of this validation.

## Go and PostgreSQL

`go build ./...` and `go vet ./...` pass. Full suite with all six fixture flags
passes: **249 pass events including subtests, 17 test packages, zero failures**.
Ten outer subprocess fixture entry tests intentionally skip; their parent tests
execute the actual isolated cases. No-test packages are not counted as passing
test packages. [Summary](../qa/u1/go-checks-summary.json).

```sh
BM01_TEST_POSTGRES=true BM1_TEST_POSTGRES=true BM4_TEST_POSTGRES=true \
BM2_TEST_POSTGRES=true U0_TEST_POSTGRES=true U1_TEST_POSTGRES=true \
go test -p 1 -json ./... -count=1
```

The pinned GoFrame pgsql driver introspects fields of same-name tables without
restricting the namespace. A default-parallel run exposed metadata from other
concurrent sparse fixture schemas and failed; it is **not claimed as passing**.
The BM1 fixture gained only the real production `api_name` column, without
weakening an assertion. Final shared-database integration serializes packages
with `-p 1`. This does not skip tests or serialize the dedicated concurrent
queue/add tests. [Command and investigation summary](../qa/u1/submission-go-full-serial-summary.json).

The final recipient-error correction also has a semantic before check: a Go
overlay restoring only the old policy check function makes all six new error
classification assertions fail. Current code passes. Unsupported queued
addresses fail permanently without SMTP; database lookup or terminal-write
faults remain retryable. Actual mixed queues deliver the two valid addresses,
fail the invalid one once, and finish. Injected API/campaign terminal-write
failures preserve pending state, recover in the running loop and do not double
count failures. This correction was independently reviewed and passed an
eight-package focused race run before the full suite.

Independent review and actual local PG/HTTP/SMTP tests cover:

- Startup dependency/migration failure propagation; default-off missing tables;
  no JWT, readonly and inactive account refusal, and administrator operations.
- Key normalization/IDNA/domain boundaries; first provenance; add/remove/import
  plus audit rollback and retry; shared/exclusive lock cancellation/recovery.
- A real held advisory lock returns typed lookup error at about three seconds;
  a shorter parent deadline remains shorter. No policy/audit write occurs.
- Single and legacy batch zero blocked writes, mixed/all-blocked handling,
  contact/queue/snapshot rollback; `send_many` per-item transactions; BM1 `1006`
  original IDs after suppression and queue/add serialization.
- API/campaign terminal suppression distinct from SMTP metrics; lookup-error
  pending work; same-running-loop recovery; cancellation cleanup; final retry
  recheck; template test, subscription confirmation/welcome and public form.
- Actual on→off campaign interruption/restart with both feature tables hidden:
  task completes, one SMTP send, one suppression, no suppression added to sent.
- Real loaded en/zh language packs preserve legacy API bytes and Chinese
  console defaults, including an independent original-v4.9 function overlay.

Focused dispatch and concurrent queue/add cases also pass `-race`. Independent
backend reviews found no unresolved High/Medium issue after the list-progress,
subscription-fixture and feature-disable completion corrections.

## Frontend and actual browser

Production and synthetic-preview builds pass; checked-in production assets are
rebuilt. Changed-source ESLint passes. Node language/state tests: 8/8; loopback
Python boundary tests: 13/13. No dependency or lockfile changed.

The existing Vue wildcard declaration was moved unchanged into a standalone
ambient file. This removes the missing-SFC import errors without relaxing its
type or adding an ignore. `tsc` still exits 2 with seven existing TSX diagnostics.
The baseline with the same declaration relocation produces byte-identical
diagnostics: **zero new U1 business type diagnostics, not a passing type check**.
[Machine summary](../qa/u1/frontend-checks.json).

Actual browser actions use only the opt-in, in-memory `.invalid` fixture. They
verify navigation, adding a synthetic record, search, cancel without removal,
checkbox-required confirmation, successful removal and cleanup. Task list,
detail and analytics show independent suppression counts, zero sent/success/
failure and 100% processed progress for an all-suppressed synthetic task. Off
mode hides the menu and disables direct access. The repaired shared close
control has a real 28px hit area; an actual click leaves zero dialogs.

| Evidence | Capture |
| --- | --- |
| Original console plus new page | [1280](../qa/u1/suppressions-1280.jpg) |
| Add | [1280](../qa/u1/add-confirm-1280.jpg) |
| Explicit removal confirmation | [1280](../qa/u1/remove-confirm-1280.jpg) |
| Task list | [1280](../qa/u1/task-suppressed-1280.jpg) |
| Task detail / close | [1280](../qa/u1/task-detail-1280.jpg) |
| Analytics | [1280](../qa/u1/task-analytics-1280.jpg) |
| Feature disabled | [1280](../qa/u1/disabled-1280.jpg) |
| Original small-screen limitation | [375](../qa/u1/suppressions-375.jpg), [768](../qa/u1/suppressions-768.jpg) |

The original 1100px minimum width persists at real 375px and 768px viewports.
This is not a no-horizontal-scroll pass; U0.1 owns the separate responsive
improvement. [DOM dimensions](../qa/u1/browser-measurements.json). Viewport
overrides were reset and temporary Chrome tabs closed.

The preview proves UI behavior only; real PG/HTTP permission and dispatch tests
are separate evidence. Neither is a claim of production deployment or the
required future Codex/Claude two-client MCP takeover.


## Final source and original-image proof

Source `4b06d3df8d4c9c2814e5debee7c88eff7de39716` is clean and contains the
reviewed Chinese-console main line (`6d4aba3f`). The earlier alignment merge
changed ancestry only; the final recipient-error correction then passed the
independent race review and the full 249-event suite. Application
source/documentation pass diff whitespace checks; generated vendor assets retain
their emitted license/CSS whitespace.

The unchanged `Dockerfiles/core/Dockerfile` builds Linux ARM64 image
`sha256:d5b7942d080710b95bf3de51259e89a3439f2e95fda95e90fe4b5369e8a1ebe9`.
The built binary and image-extracted binary both hash to
`b8c933fa269ca3c5da489e8bd5b9c3df5314fb5365de7b7451f483f4d17c63ac`.
The image was never started. Its temporary extraction container and build stage
were removed. [Machine proof](../qa/u1/image-result.json).

All 248 production asset files match the normal frontend build byte for byte;
no preview origin, synthetic token or synthetic version marker is bundled.
The subsequent delivery commit adds only this proof and its metadata. The shared
local PG fixture is retained until review is complete; the visible preview is a
separate loopback-only process with synthetic memory data.
