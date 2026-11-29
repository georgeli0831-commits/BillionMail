# U5 AI research and screening engine

Implementation date: 2026-11-30. The Go engine, original-layout Chinese UI,
owner API and MCP adapters share this contract. Release validation is recorded
separately; synthetic tests are not paid-model, desktop-client or production
deployment acceptance.

## Configuration and settings

- `BILLIONMAIL_OKWHIP_U5_ENABLED=true`: default OFF, requires U3, U1 and BM4.
- `BILLIONMAIL_OKWHIP_U5_RESEARCH_ENABLED=true`: independent research switch,
  default OFF. Missing model/key/HTTPS configuration returns `ErrNotConfigured`.
- Original supplier/model files remain the settings owner. The engine reuses
  `askai.GetModelList`, `GetModelInfo` and `ReadSupplierConfig`; it never calls
  `Models`, cloud model fallback, template synchronization or original chat code.
- Supplier names are restricted basenames. Metadata returns supplier/model names,
  titles and configured booleans; API keys and endpoint URLs are never returned.
  It reads at most 200 supplier directories/model choices, checks regular local
  configuration/model files against 64 KiB/1 MiB preflight bounds, and caps titles
  at 200 characters before returning metadata.
- Research model endpoints must be public HTTPS on 443. Local HTTP/private model
  servers are not supported by this new route. Original editor settings remain
  unchanged. Model requests never visit `cdn.billionmail.com`.

## Public Go integration

`NewStore(db)` supplies the production model loader, guarded web fetcher and SDK
client. Its private test seams are not exposed as public configuration.

| Method | Contract |
| --- | --- |
| `Metadata(ctx)` | `Status`, including configured models and honest budget note; trusted adapter authorizes metadata access |
| `Start(ctx, StartInput, authz.Principal, sourcing.Actor)` | Queue a run; returns immediately; start write plus adapter `AfterTx` are atomic |
| `Get(ctx, runID, principal)` | Current durable run state and counters |
| `Result(ctx, runID, principal)` | Up to 50 bounded company summaries, quoted discoveries and separate scores |
| `Cancel(ctx, runID, expectedVersion, principal, actor)` | Versioned, idempotent cancellation; actual context cancellation occurs only after transaction commit |
| `StartRuntime(ctx, store)` / `Runtime.Stop(ctx)` | One worker per process, actual HTTP/model cancellation and graceful shutdown |
| `SchemaStatements()` / `ValidateConfig()` | Root startup migration and preflight; no request-time DDL |

Root registers exact actions `sourcing_ai_start`, `sourcing_ai_get`,
`sourcing_ai_result`, `sourcing_ai_cancel`, `sourcing_ai_metadata`. Start, get,
result and cancel authorize their live action. Queued jobs retain only principal
IDs/scopes, never a token or model key. The worker rechecks the start permission,
active strategy, switches and cancellation before external steps and source writes.
MCP read/cancel access is confined to the original client ID; UI administrators
use the normal live administrator authorization. Root owns the actual authz,
controller, MCP catalogue, capability and runtime registration.

Owner POST endpoints are `/api/okwhip/v1/sourcing/ai/{start,get,result,cancel,metadata}`.
All five are administrator-protected and return 404 while U5 is disabled.
Start takes `{input, idempotency_key}`; get/result take `{run_id}`; cancel takes
`{run_id, version, idempotency_key}`. Transport schemas are closed, nested DTOs
are decoded strictly, and caller-supplied actor/source/credentials are refused.
The original AI Center has keyword research and a new 客户研判 tab; a company
detail link preselects the current company/strategy but never starts a job.

`StartInput`: strategy ID/version, exact versioned filters, 1–50 unique company
IDs from that strategy, `mode`, supplier/model identifiers and optional
`urls: [{company_id, urls: [...]}]` with at most three public source URLs each.
The run freezes strategy configuration, filters and company versions.

Every company result now includes `filter_result`: `classification`, the shared
search `conditions`, `applied`, `unsupported`, `corpus_truncated` and
`evidence_completeness`. This calls `sourcingsearch.EvaluateCompany` directly;
there is no separate AI interpretation of keyword or parameter matching. It runs
before research, on current company data before the next source request, after
fetching and each evidence/contact write, and once more for the final result.
Excluded records stop; a known failed condition returns `status=filtered_out`
without external research. Unknown does not itself block the normal bounded
evidence waterfall and remains unknown until recorded data actually proves it.
Existing field-completion stop rules still apply. AI inference never replaces a
recorded company type, country, identity or other strict parameter value.

`mode=research` requires a configured original model and `web` in the strategy's
allowed sources. `mode=screen` requires empty supplier/model/URLs and explicitly
returns `execution_mode=rules_only`; it does not pretend to call a model.

## Research and evidence

1. Existing sourced fields are used first. Blank values and `unknown` do not fill
   required fields. If no required fields are configured, the defaults are
   company type, entity role, products and sourced email.
2. Excluded companies, blocked domains and known forwarders/brokers receive no
   buyer research. Otherwise, use the owner URLs or homepage/contact/about. The
   shared `sourcingweb.FetchBudget` handles SSRF, robots, redirect/DNS checks,
   rate limits, body size, timeouts and context cancellation.
3. One page feeds a non-streaming completion. There are no model tools, recursive
   tool rounds or model-chosen fetch URLs. Public page text is untrusted input.
   Prompts are bounded and may be truncated; claims outside supplied text are
   rejected by literal quote validation.
4. Output is exact JSON with at most eight entries per completion and seven
   allowed fields: company type, identity, industry, products, email, food-fit
   reason and purchase-signal reason. Duplicate/unknown keys and fields, unknown
   labels, absent quotes, wrong URLs and truncated completions are rejected.
5. A fact's value must occur in its literal source quote. Classifications/reasons
   are inference: a verbatim `web_excerpt` fact is stored first, then inference
   references its same-company evidence ID. Unknown has empty value/quote/URL.
6. Shared `sourcing.Store.AddEvidence/AddContact` perform writes. Each step has a
   trusted `ai_job:<run>` actor and same-transaction job-step audit. Concurrent
   company changes cause version conflict; existing fields are not overwritten.
   Discoveries are bounded to one result per supported field. Newly found clear
   exclusions stop subsequent fetching/model calls; suspected non-buyer identity
   stops for review.
7. Email must occur in the quote and originate on the company's declared domain
   or subdomain. It is stored with `verification_status=none`, never as verified.
   Existing owner verification/source/name data is preserved. No SMTP probing,
   permutations, prospect approval, sending or scheduling exists here.

Only URL hashes, content hashes, model/strategy context hashes and retrieval
times are cached after a successful validated model step. No full page or raw
provider response is stored. An unchanged source/context within 24 hours can
skip a repeated model call. Imported evidence and private contact metadata are
not copied into the research prompt; the prompt contains company name and
bounded public page text.

## Scores, limits and lifecycle

Food-business fit, purchase signal and evidence confidence are separate, cited
dimensions. Missing evidence is `null`/unknown, not zero. Inference receives
provisional wording; unknown identity is not scored as a buyer. Evidence
confidence measures cited basic-field coverage and is not email verification.
HS codes are never interpreted into guessed product classifications. There is
no opaque overall score and no automatic approval.
The three scores are independent of `filter_result`: a provisional fit score
does not override a failed or unknown keyword/parameter condition.

- Strategy caps bound companies (further limited to 50/job), logical page
  attempts, model calls and conservative token reservation.
- Every actual source HTTP attempt, including robots and redirects, reserves a
  unit. This separate hard cap is `min(max_pages * 16, 1000)`; model calls have
  their own cap. Counters measure attempted work, including failed requests.
- Reservation is serialized message UTF-8 bytes + requested output limit + 1024
  framing units. Usage totals reported by the provider are tracked separately.
  Reservations are not released on failure. Missing/inconsistent/excess usage
  marks uncertainty and stops further calls; unaccounted output is not applied.
- The SDK sets `max_completion_tokens` for the original `openai` supplier and
  `max_tokens` for other compatible suppliers, including DeepSeek. Unsupported
  provider parameters fail explicitly, without automatic retries. This is not
  a universal provider tokenizer/billing guarantee or a dollar spending limit.
- One company result is at most 256 KiB; 50 summaries plus metadata fit the
  transport's 16 MiB response bound. An unusually large result sets
  `details_truncated=true`: discovery value/quote prefixes and citation IDs are
  retained, repeated long URLs are omitted, and all strict conditions/statuses
  remain. Full evidence, quotes and links remain in company detail. Normal-size
  results are not shortened.
- Runs are durable queued/running/success/partial/failed/cancelling/cancelled/
  interrupted records. The worker uses renewable 30-second leases. Expired
  running jobs become interrupted, never automatically resumed or recharged.
- Cancel aborts actual in-process HTTP/model work, with a 500 ms durable-state
  and permission monitor as fallback. Runtime stop also cancels active work.
  Completed, audited source steps remain visible; cancel does not undo them.

## Validation boundary

Engine tests use isolated PostgreSQL under the global fixture lease with
`-p 1`, synthetic model/fetch callbacks and a private authorization seam.
Central integration tests separately exercise registered actions, actual
database roles/tokens, UI/JWT routes and official SDK HTTP/stdio clients.
Guarded API tests use real local TLS sockets and private resolver/dial/CA test
seams. Results are recorded in `U5-VALIDATION.md`; none of these constitute
real configured provider or real desktop-client use.

Primary references checked 2026-11-30:
[existing SDK v1.40.5](https://github.com/sashabaranov/go-openai/tree/v1.40.5),
[DeepSeek Chat Completions](https://api-docs.deepseek.com/api/create-chat-completion/).

## Review corrections

Only a recorded buyer identity enables buyer-fit or purchase-signal scores.
An inferred buyer identity remains unknown until reviewed. Before a finding
commits, its shared transaction rechecks U5/research switches, live start
permission, the active strategy under a share lock and run/cancel/worker state.
Failure rolls back evidence, version changes and the job step audit together.
