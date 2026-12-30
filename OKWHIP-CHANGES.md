# Downstream change notices

## 2026-12-31 — Recover temporary Amanda status check failures

- Between recipients of an approved immediate batch, retry a timed-out or temporarily unavailable status read after 5, 15 and 30 seconds. Show the retry countdown and respect a stop request and the original approval deadline.
- Keep fresh quota, account and provider checks before the next recipient. Never replay a draft mark, a dispatch or a scheduling request. If the checks cannot complete, leave all unsubmitted recipients for manual review.

## 2026-12-30 — Amanda daily unsubscribe threshold

- In Amanda mode, pause the outreach channel only when today's unsubscribe count exceeds half its accepted deliveries. There is no rate until the first acceptance. Individual opt-outs continue to suppress the recipient immediately.
- Preserve UTC reporting, complaint holds, acknowledged events, sending limits and the original threshold for Resend and non-Amanda modes.

## 2026-12-30 — Amanda recipient failures

- Show ordinary bounces as a rolling notice. An individual recipient failure no longer pauses the mailbox or trips a cumulative task limit. The last 50 attempts can still produce a hard-bounce warning.
- Continue immediate and scheduled batches after a confirmed AliMail recipient refusal or invalid address. Each attempt counts against quota and observes the same interval. Only permanent address failures add a suppression.
- Keep provider holds, complaints, opt-outs, unknown outcomes and owner confirmation in force. Distinguish echoed addresses from provider codes and recognize a specific AliMail notice that follows a generic delivery report.

## 2026-12-30 — Keep active Amanda batches running

- Removed the fixed four-hour cutoff for active immediate and scheduled batches. The owner can still specify a scheduled cutoff.
- The first manual submission still requires confirmation within ten minutes of preview. Each later position needs the original ordered receipts and a fresh check of the whole approval. An hour of inactivity after the previous envelope's pacing wait requires a new review. The sender limit, consent, suppression, daily quota and pause controls stay in force.

## 2026-12-30 — Amanda receipts and interrupted batches

- Show fixed failure categories without storing raw SMTP replies. Previously ambiguous outcomes remain ambiguous.
- Skip a recipient only after a definitive synchronous invalid-address response. All other failures stop submission. Sender health, opt-in, suppression, spacing, quota and confirmation checks still apply.
- The owner can select only unattempted addresses from a shared draft and review a new preview. The server binds this choice to the review and rejects stale selections. Nothing resumes automatically.

## 2026-12-22 — Subscription campaigns and recipient-level comparisons

- Added a [separate, opt-in DirectMail submission route](deploy/production/DIRECTMAIL.md). The owner reviews the actual From, Reply-To, selected recipients and final copy. A missing subscription blocks this route and can be removed from the selection without removing a contact. Failure never falls back to a different route.
- Group recent interactions dynamically by email, save a reviewed snapshot via Customer Groups, or compare 2–4 randomly balanced versions. A version belongs to one recipient and one reviewed campaign. Review and delivery include the exact channel, assignment and optional deadline. The shared draft does not store the split, cutoff or channel.
- Check the copy in the browser with rules and a small bilingual text classifier trained on synthetic examples. Warnings are advisory and incomplete. No external model or customer export is required.
- For scheduled batches, an optional local cutoff up to four hours after the start stops new attempts. It cannot recall an in-flight message.
- Activity counts come from the OK Whip tracking route and existing matched replies. There is no import of provider dashboards, delivery receipts or past opens. Verify DirectMail sender configuration, actual recipient behavior and public routing separately before live use.

## 2026-12-22 — Amanda recipient checks and email activity

- Check selected domains on request and flag prior permanent bounces using the existing salted history lookup. Unchecking a recipient leaves the contact intact.
- Let the owner enable per-recipient signals for an HTML batch before review. The review shows which buttons are covered. Scheduled jobs honor the same choice. The existing recipient exclusions and final confirmation still apply.
- Show opens, individual button clicks, automated requests and replies for up to 1,000 recent accepted Amanda originals. Follow-up excludes suppressed and bounced contacts. An image load or a click cannot establish who read the message.
- The new table is created during sourcing initialization. Only eligible public website and WhatsApp destinations are wrapped. During the first 30 days the server merges repeated loads within 60 seconds per button or pixel. Links keep working after that window. Existing messages have no retroactive tracking.
- Before enabling a real batch, verify the public GET path through the deployed proxy using synthetic traffic. Check redirects, pixel loading and query redaction at the edge. No external email service or additional credentials are needed.

## 2026-12-19 — Spreadsheet recipients and review-only campaign previews

- Process spreadsheets in the browser. Reuse the direct recipient checks for each explicit selection, up to 50 addresses. Let staff reopen their own recent direct reviews.
- Return the current A/B queue restriction with the approved campaign preview. Keep the enqueue and delivery checks in place, and keep AliMail separate from delivery.
- See [the spreadsheet campaign guide](docs/okwhip/SHEET-CAMPAIGN.md).

## 2026-12-19 — AliMail mailbox verification and manual reply tracking

- Add a separate authenticated AliMail account format, two fixed broker targets,
  login-only checks and manual read-only reply matching in the admin console.
- Keep AliMail out of the dispatch pool. Retain the five-address restriction,
  the existing Gmail credentials and independent Resend campaign settings.
- See [the operator guide](docs/okwhip/ALIMAIL.md) for controls and limitations.

## 2026-11-30 — WhatsApp acquisition and focused research

- Add keyword/parameter and channel-source/identity/follow-up screening inside the
  original first-position WhatsApp workspace, with bounded immutable snapshots.
- Extend imports with optional phone/WhatsApp/source declarations and shared AI
  assessment with an explicit WhatsApp target, retaining original model settings.
- Add owner-only pending manual-identity transfer with source provenance and three
  explicit MCP query scopes. Keep unknown consent, independent channel policy,
  current permission checks and text/copy-only WhatsApp references.
- Preserve the original Chinese layout, owner branding, back navigation, email
  modules/editors, license notices and default-off rollout. No provider connection,
  sending or deployment is claimed. See `docs/okwhip/W2-VALIDATION.md`.

## 2026-11-30 — Manual WhatsApp workspace

- Add the owner's first-position WhatsApp menu entry in the original Chinese
  console, with company-linked manual identities, timeline, service drafts,
  independent consent/blocking and versioned follow-up tasks.
- Keep provider status unconfigured, official window unknown and sending false.
  Manual records are not platform receipts; images are references without loading.
- Add 14 owner APIs and 13 opt-in MCP scopes through shared services/audits;
  existing tokens gain no scope. MCP cannot opt in, reassign, unblock or send.
- Preserve the dedicated contact-blocked error and recover definite version
  refusals while retaining uncertain-operation idempotency; preserve the active
  draft tab during detail refresh.
- Original modules, editor modes, owner branding and upstream notices remain.
  W2 AI acquisition is separate. See `docs/okwhip/W1A-VALIDATION.md`.

## 2026-11-30 — Bounded AI customer assessment

- Add a Chinese customer-assessment tab and company-detail entry in the original
  console. Preserve its navigation and original Drag / AI / HTML email editors.
- Share keyword/filter evaluation with U3b, keeping strict conditions separate
  from three cited assessment dimensions. Unknown identity is never promoted to
  a buyer score by AI inference.
- Add default-off, durable research jobs using existing supplier/model settings,
  guarded direct HTTPS, source quotations, explicit budgets and actual context
  cancellation. No cloud fallback, automatic approval or sending is added.
- Add five explicitly granted MCP actions through the same Go services and live
  permissions. Source writes recheck switches, strategy, cancellation and actor
  authority in their audit transaction; old tokens gain no scopes.
- Restore the original icon/layout CSS after an isolated dependency-link build
  regression; add a 98-selector emitted-style smoke and Chinese finding labels.
- Keep original license/copyright/source notices and the owner's authorized
  OK Whip branding. WhatsApp is a separate delivery. Real provider, production
  and actual dual-desktop acceptance remain separately documented.
- See `docs/okwhip/SOURCING-AI.md` and `U5-VALIDATION.md` for scope and evidence.

## 2026-11-30 — Keyword prospecting and owner branding

- Add an AI Center entry in the original Chinese console with versioned,
  explainable keyword/parameter searches over imported candidate companies.
  Keep unknown records separate and disclose unsupported conditions.
- Add bounded official Brave discovery jobs, with API configuration and confirmed
  storage rights required before queueing. Idempotent retries never repeat an
  uncertain external attempt; provider results never automatically become leads.
- Add six opt-in search MCP scopes using the same Go services, permissions,
  transactions and snapshots as the UI. Existing credentials gain no scopes.
- At the owner's explicit 2026-11-30 request, replace console/login branding and
  favicon with the existing authorized OK Whip vector. Original navigation,
  editor modules, upstream attribution, AGPL licence and source link remain.
- Show MCP import rights as an agent declaration, not owner authorization.
  The server-persisted import source determines the displayed declaration type.
- Default search and MCP flags remain OFF. Live provider calls, production host
  deployment and actual dual-desktop MCP verification are separate acceptance.
  See `docs/okwhip/SOURCING-SEARCH.md` and `SOURCING-DISCOVERY.md`.

## 2026-11-29 — Original-console return navigation

- Preserve the original Chinese console, logo, complete navigation and authoring;
  add a top-left return row with accessible collapsed behavior.
- Read the fixed admin overview target only from trusted build configuration;
  keep the loopback HTTP exception in the independent local fixture build.
- Rebuild production assets with the already-approved N2O HTTPS target and record
  actual round-trip checks. No business API or mail transport changes.
  See `docs/okwhip/ADMIN-RETURN.md`.

Upstream baseline: BillionMail v4.9, commit `8050523d2786cde0204736eaadd0d540b73e761a`.
The upstream AGPL-3.0 licence and copyright notices remain unchanged.

## 2026-11-28 — BM0 baseline build fixes

- Declare the gRPC packages already imported by upstream source, using versions
  already present in upstream `go.sum`. Mark the existing DNS dependency direct.
  No dependency versions were upgraded and `go.sum` is unchanged.
- Mark the standalone `core/run_dev.go` developer launcher `//go:build ignore` so
  the normal package has one `main`. Explicit `go run run_dev.go` remains possible.
- Correct three upstream printf formats reported by `go vet`: the two
  `GfMd5Short` timestamp/random formats and one task-status log format.

These baseline fixes are separable from BM1 and must be reviewed first.

## 2026-11-28 — BM0.1 API-template group opt-outs

- Reject an existing contact with `active = 0` in `AddContactToGroup`.
  This check is unconditional and applies to both API send entry points.
- Preserve group-local opt-outs, other active values and the existing batch
  behavior: skip opted-out items, reject an all-skipped batch, queue valid items.
- Add isolated helper tests and a local PostgreSQL/HTTP regression fixture.
  No mail transport is started. See `docs/okwhip/BM0.1-VALIDATION.md`.

## 2026-11-28 — BM1 opt-in send identifiers and per-recipient API

- Add `BILLIONMAIL_OKWHIP_BM1_ENABLED`; only literal `true` enables BM1.
  Missing, empty and other values retain upstream API behavior.
- Enabled single sends return queue-log/message identifiers and an optional
  caller external identifier. A seven-day, API-key-fingerprint-scoped transaction
  lock prevents concurrent duplicate queue insertion; duplicate code is `1006`.
- Add `/api/okwhip/v1/send_many` with 1–100 validated recipient-specific items.
  Every item uses the existing single-send authentication, IP and contact path.
  A contact/group creation conflict may re-read that contact helper once before
  queueing; no queue or mail transport is retried.
- Add an opt-in nullable `api_mail_logs.external_id` column/index and
  `okwhip_send_ids` table through database initialization. Raw API keys are not
  stored in the idempotency table. No mail transport, webhook, read-key or UI
  feature is introduced.
- Add synthetic unit, real PostgreSQL concurrency/rollback, and loopback HTTP
  regression/contract tests. No actual email is sent by those tests.

Upstream feature hooks: the single-send request definition and controller,
API route registration, and the JWT exemption list. New code resides in the
`okwhip` packages, a new database-initialization file and queue helper/tests.
Configuration, test instructions and deployment limits: `docs/okwhip/BM1.md`.


## 2026-11-28 — BM4 opt-in API roles and startup preservation

- Add default-off `BILLIONMAIL_OKWHIP_BM4_ENABLED`, a shared exact public catalog,
  and role checks for registered protected APIs. Administrator and readonly roles
  use active database authority; readonly is limited to three aggregate reads.
- Normalize role context on cold/warm requests and keep disabled response
  compatibility. Enabled language-setting writes require administrator access.
  The cold-cache role-context omission is also fixed with BM4 disabled; legacy response fields and bytes remain unchanged.
- Preserve existing administrator identities, credentials, tokens and memberships
  during the idempotent migration. Fresh administrator/token creation is atomic;
  initialization failure reaches the startup caller.
- Propagate IP-whitelist query errors through existing `1002` handling without a
  feature flag; retain empty-list behavior and the shared send path.
- Add synthetic actual-middleware, PostgreSQL, route-table and refusal tests.
  No real mail transport or deployment is part of the change. Configuration,
  scope, upstream hooks and validation limits are in `docs/okwhip/BM4.md`.

## 2026-11-29 — BM2 opt-in signed API-mail callbacks

- Add default-off BM2 configuration validation, durable source capture before
  parser watermark advancement, API ownership snapshots and bounded resolution.
- Capture real contact/group opt-out transitions in the existing transaction,
  with one group-level event per associated API template and no artificial mail
  ownership. Preserve API references through queue rollback and template deletion.
- Add atomic stable-ID/raw-body outbox delivery, HMAC signatures, guarded HTTPS,
  bounded retries, payload retention and durable dedupe markers. Enabled BM1 and
  BM2 migration failures propagate to startup, including when BM4 is disabled.
- Add synthetic unit, real disposable PostgreSQL and local receiver regressions.
  Original frontend/assets and mail-stack definitions are unchanged. No real
  SMTP, callback, deployment or UI replacement is part of this change. See
  `docs/okwhip/BM2.md` for configuration and detailed hook/validation documents.

## 2026-11-29 — U0 original Chinese console baseline

- Preserve the original Vue console, sidebar, modules and Drag / AI / HTML
  authoring. Complete Chinese presentation labels and use Chinese for an
  unconfigured console without overwriting a saved language from browser headers.
- Preserve original editor data and email content, all five language choices
  and existing English fallback; add a visible downstream source-code link.
- Retain English fallback on the exact public API-key send routes when no
  explicit language is set; verify legacy response bytes with real language
  packs and the original v4.9 function, while keeping the console default zh.
- Rebuild checked-in production assets and provide a strictly local synthetic
  preview, real browser before/after screenshots and language regression tests.
- Document inherited TypeScript/lint failures and the original 1100px minimum
  width honestly. No new customer search/MCP, production deployment, real mail
  or AI generation is claimed. See `docs/okwhip/UI-CN.md` and validation notes.

## 2026-11-29 — U1 opt-in global suppression

- Add a PostgreSQL email/domain policy with normalized lookup keys, original
  recipient preservation and atomic, idempotent provenance/audit records.
- Guard prospect-facing Go submission and final SMTP paths; preserve explicit
  unsubscribe/admin exemptions and document direct Postfix paths outside scope.
- Keep blocked queued work in a separate permanent terminal state, failed
  lookups retryable, and suppressed counts separate from sent/success/failure.
- Campaign completion recognizes persisted `recipient_info.is_sent=3` after U1
  is disabled using only the original recipient-table completion query. These
  historical decisions are never counted as SMTP sent/success/failure; disabled
  response fields and statistics formulas stay unchanged.
- Treat unsupported recipient formats as permanent input failures, separately
  from retryable policy database failures. Queued invalid recipients fail once
  without SMTP or a suppression decision; terminal-write failures recover from
  pending without duplicating metrics or requeueing actual SMTP outcomes.
- Add administrator APIs and a Chinese list page within the original console.
  U1 requires BM4 and is disabled by default. No deployment, real mail, migration
  of real D1 data or MCP takeover is claimed. See `docs/okwhip/U1.md`.

## 2026-11-29 — U2 public opt-out and one-click headers

- Add default-off opaque-token issuance and an independently registered public
  consumer. Explicit POST atomically records global suppression, first public
  audit, original group changes and enabled BM2 capture. GET is read-only.
- Keep old signed links usable, unknown/expired links actionable and storage
  failures retryable. Acceptance never repairs tables and remains available
  after issuance is disabled. Document 365-day link/service retention and the
  separate requirement to keep U1 enabled in sender processes.
- Add both one-click headers to enabled API-template/campaign messages, retain
  the original body-link toggle and use inert links for template tests. Preserve
  exact API group attribution and avoid requeueing an ambiguous SMTP result as
  an unstarted policy lookup failure.
- Warn about missing visible body links in the original Chinese authoring
  forms. Rebuild production assets; keep synthetic preview output separate.
- Redact public bearer links from application request logs after processing;
  provide safe storage-fault warnings. External proxy logs need separate checks.
- Add real isolated PostgreSQL/HTTP/SMTP tests and offline synthetic DKIM
  verification. The test-only `go-msgauth` dependency is not production signing.
  No deployment, real email, WhatsApp connection or two-client MCP takeover is
  claimed. See `docs/okwhip/U2.md` and `docs/okwhip/U2-RUNBOOK.md`.

## 2026-11-29 — U1 invalid group-address follow-up

- Skip unsupported addresses selected from an existing campaign group or tag
  filter instead of rejecting the whole mixed group. Return `skipped_count`
  only with U1 enabled and include a localized positive-count success message.
- Preserve recipient bytes, transactional suppression checks, all-invalid
  rollback and explicit API/test-send input refusal. Keep U1-off response bytes,
  including the existing English fallback for its all-invalid error.
- Add real PG/HTTP and language-pack regressions, and document U2's existing
  reverse-proxy quota and repeated-request inference limitations. See
  `docs/okwhip/U1-INVALID-GROUP.md`. No deployment or real mail is performed.

## 2026-11-29 — UM scoped local MCP foundation

- Add default-off, per-client agent credentials, current-role/action checks,
  durable rate limits and audited calls. UI and MCP share Go application services
  and the same suppression transaction; MCP cannot send, remove or import.
- Keep the Go agent listener on a separate loopback interface. Add owner-only
  token management and a Chinese connection page inside the original console.
  Tokens are hash-only and shown once; actual client configuration is owner-led.
- Add a separate Node 24 transport package using official MCP SDK `1.32.2` and
  `zod 4.6.7`, both MIT licensed, with a package lock and `npm ci`. It forwards Go
  schemas and tokens without implementing business rules. The original core
  Go/toolchain and Dockerfile remain unchanged; Node is a separate local runtime.
- Add genuine PG/HTTP/SDK engineering verification and explicit desktop
  acceptance procedures. Engineering clients do not prove actual desktop access;
  strategy, candidate, image/draft and language tools follow in U3/U7.

## 2026-11-29 — Intentional statistics error correction

Five original task/API aggregate queries discarded database errors and could
report a fabricated zero. They now return the existing UI error response format
and an explicit MCP failure, regardless of feature flags. Successfully queried
zero values remain valid. Normal controller HTTP responses are byte-identical
in 36 comparisons against the original controller implementation; all ten query
boundaries have fault regressions. This narrow correction was approved with
Claude review message 139. See `docs/okwhip/UM-SERVICES.md`.

## 2026-11-30 — U3a customs import and candidate preparation

Added versioned sourcing strategies, bounded local CSV/XLS/XLSX mapping and preview, candidate/evidence/contact/review pages, duplicate suggestions and owner-only atomic approval inside the original Chinese UI. Existing menus and editors remain. Thirteen opt-in MCP preparation scopes use the same Go service; existing tokens gain none. U3 defaults off and requires U1/BM4. See docs/okwhip/U3-CUSTOMS.md for boundaries, dependency/license changes and honest acceptance status. This change does not execute AI searches, send mail or deploy.

## 2026-12-01 — Customer audit archive respected by other modules

Lists and pickers in the other modules now leave out records that the customer audit logically archived. This covers candidate companies, strategy and WhatsApp acquisition pickers, WhatsApp identity lists, and the original `GetContactsWithPage` in `internal/service/contact/contact.go`. Company detail flags archived contacts instead of dropping them, so write paths are unchanged. Blocked or opted-out WhatsApp identities are always listed. Reads by id, exports, suppression and send eligibility are unchanged, and Undo lists the record again. See docs/okwhip/CUSTOMER-AUDIT.md.
