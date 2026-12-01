# AI research output diagnostics

This change exposes bounded rejection reasons. It does **not** establish why an earlier provider response failed, repair an unobserved response, or accept weaker evidence.

## Evidence and boundary

The prior live acceptance completed with known token usage and repeated `MODEL_OUTPUT_INVALID` failures. The application did not retain raw replies; those historical failures cannot be retrospectively assigned a particular JSON, classification or quotation cause. Existing valid offline output fixtures pass the current prompt/validator contract.

The adapter still uses its existing thirty-second constructor limit, output limit of 4096, non-streaming JSON mode and disabled DeepSeek/Qwen thinking. Existing usage settlement runs before content validation. No prompt, evidence rule, retry, token budget, supplier configuration or acceptance permission was changed.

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
