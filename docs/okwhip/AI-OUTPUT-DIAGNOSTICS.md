# AI research output diagnostics

The diagnostic commit exposes bounded rejection reasons. It does **not** establish why historical provider responses failed. The subsequent targeted unknown-placeholder compatibility fix is described separately below; it does not accept weaker evidence.

## Evidence and boundary

The prior live acceptance completed with known token usage and repeated `MODEL_OUTPUT_INVALID` failures. The application did not retain raw replies; those historical failures cannot be retrospectively assigned a particular JSON, classification or quotation cause. Existing valid offline output fixtures pass the current prompt/validator contract.

The adapter still uses its existing thirty-second constructor limit, output limit of 4096, non-streaming JSON mode and disabled DeepSeek/Qwen thinking. Existing usage settlement runs before content validation. The diagnostic-only commit did not change the prompt, evidence rules, retry, token budget, supplier configuration or acceptance permissions.

## Added diagnostic contract

`output_error_reason` is an optional, closed enum on a saved company result and its corresponding run error. The outer `error_code` remains `MODEL_OUTPUT_INVALID`; typed errors still unwrap to the existing `ErrInvalid` sentinel. Other error codes clear the run detail so an unrelated failure does not inherit an older model diagnosis.

The enum identifies actual rejection branches:

- JSON syntax, encoding, type, exact property names, duplicate properties and explicit null.
- Content/finding limits, unsupported or repeated fields, value/quotation bounds and unsupported labels.
- Non-empty unknowns, a source absent from the supplied pages, missing values/quotes, non-verbatim quotes and non-verbatim fact values.
- Required inference/fact labels, unsupported company/role categories and the existing contact source/time/format rules.
- Invalid model answer count, finish reason or tool calls, while preserving reported usage.

The shared strict JSON decoder remains the acceptance gate. A separate bounded classifier runs only after it has rejected a response and returns an enum; it never accepts output or returns submitted values. Unknown enum values cannot serialize model text and are safely ignored when reading saved JSON.

No response body, prompt, customer value, quotation, source URL, credential, field contents or provider error text is added to storage or logs. Existing JSONB stores the optional fields; no database migration is required. Older records remain readable and show that no detailed reason was recorded. The UI uses a fixed Chinese allowlist and does not echo an unknown code as arbitrary text.

## Validation

- Existing valid output/prompt and adapter fixtures pass unchanged.
- Offline cases distinguish the listed JSON/evidence/classification/contact and model-envelope failures; they retain `errors.Is(ErrInvalid)` compatibility and one-call/known-usage behavior.
- An isolated PostgreSQL regression persists the same reason on the run and company result, verifies no raw synthetic response is stored, and verifies zero accepted evidence/mail contacts and exactly one model callback.
- Existing known-truncation continuation and missing-usage protections pass.
- The whole `sourcingai` package passes with `U5_TEST_POSTGRES=true`, the existing shared fixture lease and `-p 1` (7.050 seconds). All network/model callbacks are synthetic; no live provider was called.
- Twelve UI tests pass, including the closed backend/frontend enum contract, rejection of unsafe display values, legacy records and compilation of the actual assessment Vue components.
- Targeted ESLint and strict TypeScript checks pass for changed UI/type files. Go formatting and `git diff --check` pass.

## Next live check

After normal source review, build and deployment, explicitly run **one company** with a one-call model allowance. Read the saved run/company `output_error_reason` and known usage. Do not repeat a batch or claim the historical failures are fixed. Use that concrete reason to reproduce and repair the actual contract mismatch locally; preserve the evidence and role/type gates and perform another narrow acceptance only when justified.

This diagnostic change itself performed no production access, paid call, push or deployment.

## Confirmed unknown-placeholder compatibility fix

A subsequent controlled live diagnostic identified `UNKNOWN_NOT_EMPTY` for one company: a finding labelled unknown carried a value, quotation or source. The exact contents were not retained, and this does not establish the cause of the earlier batch failures.

After the existing supported-field, uniqueness, value/quote bounds and label checks, an unknown finding is now reconstructed with empty value, quotation, source, retrieval time and evidence IDs. Those model-supplied extras are discarded, never fetched or persisted. This prevents an unsubstantiated placeholder from invalidating independently valid findings in the same reply.

The change intentionally accepts this metadata shape by losing information. It does not convert unknown into fact/inference, write unknown evidence, overwrite an existing known classification, create a contact, grant channel consent or approve a prospect. The existing `addFinding` unknown branch performs no evidence/contact write. Phone and WhatsApp findings still require fact labels before normalization; unknown contact findings remain rejected. Email unknowns retain their pre-existing empty-unknown behavior. Every non-unknown source, literal quote, fact value, classification and contact rule stays unchanged.

The prompt now asks the model to omit unavailable fields or emit entirely empty unknowns and explicitly to omit absent phone/WhatsApp fields. The old diagnostic enum remains readable for historical runs.

Offline regression mixes a valid source-quoted fact with untrusted unknown extras and verifies their removal. It also verifies unsupported/duplicate/oversized fields and unknown contact labels still fail, and that false sources, fact values and quotations remain rejected. The isolated PG regression verifies one model call and one existing page fetch, known usage, only the valid new evidence, no guessed contact, no approval, preserved known classification, and no discarded unknown payload in results, runs or evidence. Whole `sourcingai` PG regression is run under the shared fixture lease.

This local fix makes no production or paid request. Normal review/build/deployment and one explicit live-company acceptance remain separate steps.

## Preserve independently valid findings with explicit partial results

A later controlled single-company diagnostic returned `FACT_VALUE_NOT_VERBATIM`. The old validator rejected the complete reply as soon as any item failed. Without retaining that reply, no claim is made about which other items in that live reply were valid or about earlier batch failures.

The validator now performs all global JSON, field, uniqueness, bounds, label and contact-fact checks first. Those failures still reject the complete reply. It then applies the same source, quote, literal fact, classification and contact predicates independently. Only three item-level reasons may be isolated: `FACT_VALUE_NOT_VERBATIM`, `QUOTE_NOT_VERBATIM` and `SOURCE_URL_NOT_SEEN`. A rejected item is discarded whole; it is never reclassified as inference, guessed, fetched or written as evidence/contact data.

If at least one strictly valid non-unknown finding remains, it can be applied through the existing transaction and authorization guards. A deduplicated, bounded `output_warnings` array stores only a closed field name and closed reason code, never the rejected value, quote or URL. The company and run are marked partial with `MODEL_OUTPUT_PARTIAL`; unrelated stronger errors retain their own code. If all items fail, the result remains `ErrInvalid`/`MODEL_OUTPUT_INVALID` and no finding is exposed. An empty or all-unknown model reply is not business success: the company stays unknown and the run becomes partial with `MODEL_NO_USABLE_FINDINGS`.

The prompt now explicitly asks for inference when industry/products are summaries; fact values must still be a continuous quote substring. Code does not downgrade a bad fact. Timeout, output cap, thinking controls, budget settlement, source list, fetch policy and retry behavior are unchanged.

Offline tests cover mixed valid/rejected findings, full rejection by global guards, closed warnings, invalid contacts and all-invalid responses. An isolated PG case verifies one model call/page fetch, known usage, persisted partial status/warnings, only the valid product evidence, no discarded payload, no contacts/approval and no retry. Empty/all-unknown cases verify honest unknown/partial status. The entire sourcingai PG package passes under the shared lease (8.503 seconds). Fourteen UI tests, targeted ESLint and strict TypeScript checks pass; UI distinguishes retained partial results, fully rejected output and no usable conclusions.

This is a local source fix awaiting independent review, normal build/deployment and a controlled live acceptance. No extra provider request was made by this implementation task.

### Preflight correction from independent review

The first partial implementation could isolate a bad source/quote/fact before reaching a later company-type/role enum or classification/email label check on that same item. Although that item was discarded, doing so violated the required whole-response contract. Partial mode now checks every non-unknown field's enum and dedicated label contract during global preflight, before any semantic isolation. Unknown canonicalization and the three-entry separable allowlist remain unchanged.

The strict, atomic entry point keeps source/quote/fact rejection ordering; research uses the detailed partial entry point with the earlier global checks. The existing independent overlay's four assertions were rerun unchanged: all four failed on e249 and passed with this fix. Their source SHA remains `c9f661d56078fddfbd580cf5e0fd94590e5d0bc219ba306082a1f65d145267a4`. Committed regression adds both item orders, food/purchase labels, strict-reason compatibility and unknown normalization. No translation, UI, provider, budget or storage behavior is changed by this correction.
