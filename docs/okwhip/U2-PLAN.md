# U2 implementation contract

Approved technical decisions: Claude desktop discussion messages 123, 125, 127
on 2026-11-29; N2O `BILLIONMAIL-CONSOLE.md` at `d1e6427`. This document concerns
the new feature and expected behavior. No deployment, real mail or credentials.

## Issuance and public acceptance are separate

- Literal `BILLIONMAIL_OKWHIP_U2_ENABLED=true` enables issuance. Startup requires
  U1 and BM4, plus a configured trusted HTTPS public origin. Invalid enabled
  configuration fails startup. Off preserves original outgoing behavior.
- The public consumer remains registered independently of all three switches.
  It never creates tables. Existing tokens can still record suppression/audit
  and group opt-out when the existing schema is available, even after issuance
  is disabled. GET only shows confirmation; explicit POST is the only mutation.
- Missing token storage may fall back to a verified legacy JWT and its original
  group validation. Missing policy/audit storage for a new token or manual
  request returns explicit retryable 503, with original-link/reply guidance.
  It must not fake success or bypass legacy verification. Log time/reason only,
  without plaintext email or raw token. Unknown/expired tokens show the manual
  form, not a dead-end 404.

## Tokens, HTTP and provenance

- CSPRNG opaque token, at least 128 bits (use 256). Persist only its SHA-256 hash,
  purpose `unsubscribe`, original recipient, group, API template or task, log/item
  IDs where known, issued_at and expires_at. Valid for 365 days. Do not rotate or
  repurpose the legacy signing key. Never log or audit the raw token.
- One-click POST accepts RFC 8058 `List-Unsubscribe=One-Click` in URL-encoded or
  multipart form data. No cookie/login/CAPTCHA requirement and no redirect.
  Header URLs are direct trusted-origin HTTPS URLs, outside click tracking.
- Manual fallback accepts an exact email only, never a domain policy. Body limit
  2KB, actual remote IP 10/minute and normalized email 5/day. Do not trust arbitrary
  forwarded headers. Existing active suppression repeats succeed idempotently;
  valid-token one-click is not subject to the small manual-form quotas.
- Generic responses do not disclose customer membership. Public requests use
  actor `public`; internal jobs use `system`, never an administrator identity.

## Atomic opt-out

Use a same-transaction internal public/system helper, not nested `Store.Add`.
Take the exclusive suppression gate before contact locks, never upgrade shared
to exclusive. Suppression, public audit, exact group active=0 and BM2 capture
commit or roll back together. Preserve existing first source/time; a removed
rule can be re-added by a later explicit opt-out with any valid token/manual
form. Dedupe against the active entry/generation, not a forever-consumed token.
Already inactive or absent group rows must not prevent global suppression.

## Outgoing scope and console

- Every API-template and campaign message gets both one-click headers while
  issuance is on, regardless of the old unsubscribe toggle. Visible body links
  still follow that toggle. Warn in the original console when a selected template
  has no visible opt-out link. Preserve original authoring/data and Chinese shell.
- Template test sends use only an inert generated preview link. Subscription
  confirmation/welcome, administrator alerts and unsubscribe notices get no
  one-click headers. Do not attach headers in the common exempt `Send` path.
- API group identity comes from template.GroupId or its exact automatic API
  group, not an email-only cache. Off preserves the old path. Test one address
  in two groups. Preserve original recipient bytes.
- Temporary token/policy storage failure before SMTP must keep work retryable;
  invalid immutable issuance input is a permanent failure. Do not create poison
  pending loops or requeue already handed-off SMTP results.

## Verification and operations

- Real isolated PG/HTTP tests: atomic rollback/audit, duplicate and remove/re-add,
  expiry/unknown/manual, limits, cookie-free one-click, GET zero writes, old JWT
  compatibility, all-switches-off acceptance with existing tables, missing-table
  503/no false success and no-email logs, two-group attribution.
- Actual raw-message synthetic DKIM signing/verification must cover BOTH headers;
  changing either header must invalidate that signature. Existing Rspamd config
  support alone is not this proof. No production DKIM claim before deployment.
- Full Go build/vet/tests, frontend build, original Dockerfile image, independent
  review and relevant actual console/public-page screenshots before PR delivery.
- Keep token/policy tables and acceptance service available for issued mail.
  Sender processes must keep U1 enabled for global enforcement. Acceptance being
  online and sender U1 being on are separate release checks; without both, do not
  claim global opt-out enforcement. Do not drop the tables on rollback.

Primary protocol reference: [RFC 8058](https://www.rfc-editor.org/rfc/rfc8058.html).
Operational context: [FTC commercial-email guide](https://www.ftc.gov/business-guidance/resources/can-spam-act-compliance-guide-business).

Shared fixture: existing synthetic PostgreSQL on 127.0.0.1:25439. Each test owns
its schema. Acquire `/private/tmp/billionmail-postgres-fixture.lock` through
`artifacts/u2-validation/run-fixture.py` for every PG test command and use `-p 1`;
the pinned driver's same-name schema introspection makes package-parallel fixture
tests unreliable. This does not serialize goroutines in the concurrency tests.
