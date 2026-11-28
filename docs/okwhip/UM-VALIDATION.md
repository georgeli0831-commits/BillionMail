# UM engineering validation

Checked 2026-11-29 on top of merged fork main
`1c6f82abbf4a9b5e6d3a3fe540b686cc0cf2448a`.
This is engineering evidence, not completed actual desktop MCP acceptance.

## Complete Go regression

`go build ./...` and `go vet ./...` passed. The complete serial package run
reported **360 test/subtest pass events across 23 passing packages, zero failures**.
[Machine summary](../qa/um/go-checks-summary.json).

```sh
BM01_TEST_POSTGRES=true BM1_TEST_POSTGRES=true BM4_TEST_POSTGRES=true \
BM2_TEST_POSTGRES=true U0_TEST_POSTGRES=true U1_TEST_POSTGRES=true \
U2_TEST_POSTGRES=true UM_TEST_POSTGRES=true UM_TEST_SDK=true \
UM_NODE_BINARY=/opt/homebrew/opt/node@24/bin/node \
GOCACHE=/private/tmp/billionmail-go-cache \
go test -p 1 -json ./... -count=1
```

The shared PG fixture lease was held for the entire build/vet/test run. The
16 top-level skip events comprise 14 internal fixture entry points whose opt-in
parents execute them in isolated subprocesses, plus the two manual browser /
desktop entries. They are not 16 missing feature suites. The manual desktop
entry was exercised separately below. The command does not start the mail stack.

## Identity, application services and boundaries

- Original RBAC startup order, schema rollback/idempotency, zero startup tokens,
  owner confirmation and current active administrator authority were checked.
  Agent scopes, expiry, revocation and mixed-role refusal are checked live.
- Concurrent issuance has one account/token/audit and one secret-bearing response.
  An 80-call quota test permits exactly 60, explicitly rate-limits 20 and keeps
  the durable counter at 60. Audit failures prevent business writes.
- Suppression writes and successful MCP completion commit together, including
  idempotent replay. Callback failure and an actual deferred COMMIT failure roll
  back policy, native audit and successful call completion. UI provenance stays
  compatible; MCP provenance comes from the authenticated client.
- Three original aggregate controllers and MCP use the same Go service.
  **36 complete HTTP response-body goldens** cover English/Chinese, flags and
  populated/empty data; both old-controller overlay and current code match.
  Ten query-fault checks verify the intentional old fake-zero correction.
  Normal zero responses and original field order/null values remain unchanged.
  Held-table locks verify request deadline cancellation and recovery.
- Owner HTTP tests use actual JWT/RBAC with claims that still say admin while
  database authority changes. Readonly/inactive/agent/cookie-only/agent-bearer
  refusals, no-store, one-time secret, replay, strict JSON and rollback were tested.
- Go private HTTP tests verify all five tools, cross-read, strict key casing,
  duplicate/null/unknown input refusal, empty/duplicate Origin refusal and parent
  cancellation. The main API inventory contains only three protected owner
  routes; the Go agent and Node MCP routes are never public-main exemptions.
- Independent reviews reproduced then verified fixes for strict JSON, Origin,
  shutdown cancellation, false revocation responses and custom agent ports.
  Targeted race runs passed for identity, services, original controllers,
  suppression, owner HTTP and private HTTP. No unresolved review blocker remains.

See [identity](UM-AUTH.md), [services](UM-SERVICES.md) and
[transport](UM-TRANSPORT.md) for exact contracts and limits.

## Real Go/PG with engineering SDK clients

The complete run includes actual PostgreSQL and the real Go application functions,
with official SDK clients over HTTP and stdio. Each independently calls all five
tools; both write their own synthetic suppression, cross-read the other's rule,
and retry an idempotent write. PG readback checks both five-tool call inventories,
server-derived source/actor, two policies/two native audits, and no bearer or
email values in the call ledger.

[SDK receipt](../qa/um/sdk-real-go-pg.json) explicitly says
`desktop_clients_verified=false`. Stub transport tests separately pass 15/15;
locked Node 24 install/check/build succeeds and the production dependency audit
reported zero vulnerabilities at this check. This is not a protocol-v2 claim.

## Original console and owner workflow

22 frontend Node tests, 25 static-preview Python tests and five acceptance-bridge
boundary tests pass. Changed Vue/TS files pass ESLint. Production build, copy and
separate fixture build pass. All **250** production files match the same normal
build by path and SHA-256; no cross-rebuild hash-stability claim is made.
[Frontend/transport summary](../qa/um/frontend-transport-summary.json),
[production manifest](../qa/um/frontend-production-manifest.json).

The inherited seven TSX diagnostics remain byte-identical to the baseline:
`tsc --noEmit` exits 2. No `vue-tsc` is installed; full Vue template typechecking
is not claimed. The inherited console minimum width remains 1100px: a 1280px
viewport fits, while 768px and 375px retain horizontal overflow. This is not a
mobile-responsive pass. [Measured sizes](../qa/um/browser-measurements.json).

Actual browser checks used the rebuilt original Chinese shell/sidebar. They
verified unconfirmed issue/revoke are disabled, cancel does not mutate, closing
the synthetic one-time secret removes it from the DOM, and explicit fixture
revocation updates the record. Those preview credentials are fixed inert display
strings and cannot authenticate. Disabled, forbidden and unavailable states show
honest unknown/off states with no management writes.

| Browser evidence | Screenshot |
| --- | --- |
| Original shell + MCP clients | [1280](../qa/um/mcp-clients-1280.jpg) |
| Inherited narrow-screen limit | [768](../qa/um/mcp-clients-768.jpg), [375](../qa/um/mcp-clients-375.jpg) |
| Explicit confirmation required | [issue](../qa/um/issue-unconfirmed-1280.jpg), [revoke](../qa/um/revoke-unconfirmed-1280.jpg) |
| Inert synthetic one-time secret | [display-only](../qa/um/issue-synthetic-once-1280.jpg) |
| Synthetic revoked state | [revoked](../qa/um/revoked-synthetic-1280.jpg) |
| Off / permission / capability fault | [disabled](../qa/um/mcp-disabled-1280.jpg), [forbidden](../qa/um/mcp-forbidden-1280.jpg), [unavailable](../qa/um/mcp-unavailable-1280.jpg) |
| Real Go owner API, initial zero tokens | [empty owner page](../qa/um/mcp-real-owner-empty-1280.jpg) |

## Manual workbench preparation, actual desktop acceptance pending

A short opt-in workbench run used actual isolated Go/JWT/RBAC/PG owner and agent
services, plus Node HTTP and the strict Python local UI bridge. Readiness checks
used no bearer. The original UI successfully logged out an old synthetic session,
logged into the isolated owner session and loaded a real empty token list.
**No MCP credential was issued** by the assistant. Sentinel shutdown succeeded;
all three fixed listeners stopped, private manifests were removed, and the
fixture schema was dropped. [Count-only smoke receipt](../qa/um/desktop-smoke.json).
A prior smoke also verified schema count zero after cleanup.

Desktop Claude reviewed implementation/delivery head `09abb682` and explicitly
approved its engineering code in message 146. It inspected the identity, atomic
audit and transport boundaries; it did not independently rerun the 36 wire
goldens and relied on the root's recorded tests for those. Four nonblocking
operational notes (agent accounts, expiry, HTTP catalog overhead and growing
refusal audit) were added to the auth/transport documentation. This review is
not evidence of actual Claude MCP tool use; the PR remains Draft.

The Node readiness probe initially used an empty body and could not reach its
unauthenticated boundary; it now sends a fixed empty JSON object without any
credential. An independent short probe verifies this. The helper's local logout
exception enables original UI session clearing without forwarding it or changing
PG. Other writes stay refused outside the three exact owner routes. Independent
review and all five Python boundary tests pass after these fixes.

Actual Codex and actual Claude must each load their own owner-issued token,
call all five tools, cross-read and match Go audit identities. This remains
**pending**; no real client configuration was changed. The ready-to-run
[desktop acceptance guide](UM-DESKTOP-ACCEPTANCE.md) contains placeholder-only
configuration and an explicit separate acceptance checklist.

No production deployment, real mail, external AI, customer import, paid source,
WhatsApp number or full authoring/translation MCP takeover occurred. U3/U7 still
own the later strategy/candidate/authoring/asset/version workflow.

## Original image build

Clean implementation source `ef13c725ca6b6deece85530e19437a8c7434f28b` was cross-compiled to Linux
arm64 and built with the unchanged original `Dockerfiles/core/Dockerfile`.
A container was created only to extract and compare the Go binary, then removed;
the image/entrypoint was never started. [Machine receipt](../qa/um/image-result.json).

- Image ID: `sha256:54d960c8cf0b3c63dfc91d1cb4b3f181eb3f646cef52879781d0f2ec0b84314f`.
- Built and extracted binary SHA-256: `e9aa134536e0d9b8d4ab8dd7b27012d546fdd47526aa135cc149b97c3d13acd1`.

The later delivery commit changes validation evidence only. Node remains a
separate local runtime; this build does not establish a production MCP topology.
