# U2 integrated validation — 2026-11-29

Scope: public/global opt-out, original Chinese-console hints and outgoing
one-click metadata. No production deployment, real customer data, external AI,
WhatsApp account or two-client MCP takeover is included.

## Go and isolated PostgreSQL

Final `go build ./...` and `go vet ./...` pass. The full suite with all seven
fixture flags passes: **316 pass events including subtests, 20 test packages,
zero failures**. [Machine summary](../qa/u2/go-checks-summary.json).

```sh
BM01_TEST_POSTGRES=true BM1_TEST_POSTGRES=true BM4_TEST_POSTGRES=true \
BM2_TEST_POSTGRES=true U0_TEST_POSTGRES=true U1_TEST_POSTGRES=true \
U2_TEST_POSTGRES=true go test -p 1 -json ./... -count=1
```

Every local PG command also acquires the fixture lease described in U2-PLAN.
Package serialization avoids the pinned driver's cross-schema metadata leak;
it does not serialize the goroutines in concurrency tests. Ten outer fixture
entry tests skip because their parent tests run the subprocess cases. The
explicit browser harness is the eleventh intentional skip in the ordinary
suite; it was run separately and passed after actual browser actions.

The first full run exposed a stale route-inventory test, not a passing run.
The corrected tests keep fixed expected inventories/counts, preserve unknown
route refusal and exercise all 16 BM1/BM4/U1/U2 combinations. Actual public
GET/POST binding is independent of those flags; wrong methods/prefixes remain
unclassified. A focused actual-route race run passes before the final full run.

Reviewed real PG/HTTP/SMTP tests cover:

- Token entropy/hash-only storage, 365-day expiry, purpose and exact attribution;
  startup dependencies and migration rollback; acceptance performs no DDL.
- GET zero writes; cookie-free URL-encoded/multipart one-click; manual limits,
  membership privacy, original bytes and exact normalized matching.
- Atomic policy/audit/group/BM2 changes, including an actual deferred constraint
  that fails at COMMIT after callback writes. All affected rows roll back and a
  repaired retry succeeds. Duplicate and owner-remove/re-add generations work.
- Old signed links and original validation; all-flags-off acceptance; missing
  token-table legacy-only fallback versus explicit 503 for unavailable required
  global storage. Unknown/expired links offer a usable manual form.
- Actual access logs and safe timestamp/reason warnings on handled 503 faults,
  plus old static-page logging. Token/email/Referer/User-Agent probes are absent.
  These handled faults do not produce a framework error file; no arbitrary
  framework-exception coverage is claimed. External proxy logs are separate.
- Both headers on API/campaign mail, body toggle retained, exact two-group API
  attribution, inert test links and exempt common-send paths.
- A real synthetic SMTP server captures raw DATA. Offline DKIM Sign/Verify with
  a synthetic key covers both headers; changing either fails verification.
  This is not live Rspamd, production DNS, delivery or provider acceptance.
- Before-SMTP lookup failure leaves pending with zero DATA. After one complete
  DATA followed by disconnect, a reconnect-time lookup outage retains the SMTP
  failure and terminal result: one DATA, no queue replay as unstarted work.

Storage/public and outbound/frontend were independently reviewed, including
targeted race runs. No unresolved High/Medium issue remains. Three advisory
HTML-parser findings were fixed with genuine failing-before/passing-after
cases. The advisory handles its documented static HTML scope and does not
compute visibility from arbitrary external CSS.

## Frontend and actual browser

Node QA **14/14**, Python preview-boundary tests **15/15**, changed-source
ESLint (7 files), production build and isolated fixture build pass. The normal
build and checked-in production tree have **248 identical files**, fingerprint
`b36a99cef767df9e0e2e766362781b566c85ae699a227d35768cefb311288a5c`;
six preview-marker checks have zero hits. Fixture output remains separate.
[Frontend summary](../qa/u2/frontend-validation-summary.json).

Type checking still exits 2 with seven existing TSX diagnostics. Baseline
`49a6f920` under the same dependencies has byte-identical output: zero new
diagnostics, **not a passing type check**. No frontend dependency changed.
The only new Go dependency is test-only `go-msgauth v0.7.0` for offline DKIM.

Actual original-console actions verify missing and hidden body links show the
Chinese advisory, selecting a visible link clears it, and both API and campaign
forms retain the original sidebar/layout. These synthetic fixtures cannot send
or save real mail. Runtime-off logic has unit/handler coverage; no separate
actual-browser off-state result is claimed for U2.

The public browser exercise uses the actual Go controllers and a disposable PG
schema. It confirms an issued token, visits expired/unknown links and submits
the manual form. Count-only readback shows **2 global rules, 2 public audits,
1 token group inactive, its other group still active, and both manual-address
groups inactive**. The private synthetic URL manifest is removed during normal
cleanup and is not published. [PG readback](../qa/u2/browser-pg-results.json).

| Evidence | Capture |
| --- | --- |
| API missing link / hidden link | [missing](../qa/u2/api-missing-link-1280.jpg), [hidden](../qa/u2/api-hidden-link-1280.jpg) |
| API visible link, advisory cleared | [1280](../qa/u2/api-visible-link-1280.jpg) |
| Original campaign editor | [full page](../qa/u2/campaign-missing-link-full.jpg) |
| Public confirmation | [1280](../qa/u2/public-confirm-1280.jpg), [768](../qa/u2/public-confirm-768.jpg), [375](../qa/u2/public-confirm-375.jpg) |
| Expired/manual fallback and success | [expired](../qa/u2/public-expired-375.jpg), [form](../qa/u2/public-manual-375.jpg), [success](../qa/u2/public-manual-success-375.jpg) |
| Inherited console small-screen limit | [375](../qa/u2/campaign-375.jpg), [768](../qa/u2/campaign-768.jpg) |

Public pages fit actual 375/768/1280 viewports. The original console retains
its 1100px minimum at 375/768; this is explicitly **not** a responsive pass.
[Measured dimensions](../qa/u2/browser-measurements.json). Temporary Chrome
viewport overrides were reset and QA tabs closed. The shared PG fixture remains
available for later work; this test's schema was cleaned normally.

## Original image

Frozen implementation `861dfcce2e798b9b914b15d1c6512e8235e2cd2d` was clean
when built using the unchanged `Dockerfiles/core/Dockerfile`. The Linux ARM64
image is `sha256:b2bca5ea92c67b31e95e3117859489629269edf3192c4f287a61e4177db97d49`.
The built and image-extracted binary both hash to
`514fae90c6fd0f51ee0459aeb6cb99bbd9cd338faa0037a64add0de1bf5e9738`.
[Machine receipt](../qa/u2/image-result.json).

The image was never started. Its temporary extraction container and build
stage were removed. This documentation-only delivery commit adds the receipt;
it changes no executable source or production asset. Build evidence is not
deployment, mail-stack execution, live DKIM or two-client MCP verification.
