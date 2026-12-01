# AI 审查客户数据（customeraudit）

Okwhip modification, 2026-12-01. Owner: Claude. Package `core/internal/service/okwhip/customeraudit`, admin API `/api/okwhip/customer-audit/*`, page 客户开发 → AI 审查客户数据.

## Scope
PostgreSQL only: `okwhip_sourcing_companies` (candidates), `okwhip_sourcing_prospects`, `okwhip_sourcing_contacts`, original `bm_contacts`, `okwhip_whatsapp_identities`. Website D1 inquiries are **not** synchronized in this round; the page says so.

## Runs (snapshot cursor)
- Create freezes the exact ids in scope into `okwhip_customer_audit_scope`. The total is the number of ids frozen. Rows created later are not part of the run.
- `step` walks the frozen ids, one cursor page (500 rows) at a time, then pairs key groups (200 per page). The UI repeats until `completed`.
- A frozen row that is deleted, or no longer matches the filter, by the time it is read is counted as `drifted`. It is not counted as scanned data. A run that ends with drift has `error = snapshot_drift`, and the page says so.
- Counters: total, processed, skipped (already archived), drifted, quality, duplicates, conflicts, reviews, failures, AI calls/failures/tokens.
- Full = all kinds and no filter. Filters: strategy, import batch (also `okwhip_sourcing_import_members` when that table exists), company status, contact group, created range. A kind that cannot honour a filter is skipped and reported (`filter_not_applicable`); the scope is never widened.
- D4 conditions (`recorded`): country, state, company type (standard code or manual label, one OR criterion), industry, size band, purchase products, HS codes. They are validated with `sourcing.ValidateFilters` and compared by `sourcingsearch.RecordedStatus`, the same comparison the strategy search uses (case-insensitive fields, taxonomy key for manual labels, whole-phrase products). Only companies that match are in scope. A company whose compared field is not recorded is not a match; the count is reported as `recorded_unknown`. They narrow companies, prospects, company contacts and WhatsApp identities through their company; mailing-list contacts have no company and are skipped (`filter_not_applicable`). An edit after the snapshot that stops a row matching counts as drift.
- Not reused, stated on the page: keywords (include all / any / exclude), website and public email availability, evidence completeness, purchase date range, minimum shipments. They read evidence or contacts. "Copy from strategy" copies only the reused conditions and lists the set conditions it ignored.
- One scanning run at a time. Run creation is idempotent per admin.

## Findings
Deterministic keys first:
- **exact**: complete canonical copies.
  - Companies: same strategy and version, normalized name, domain, country, state, role, canonical `data`, status, exclusion reason. The extra copies must have no prospect, no WhatsApp identity, and the same contact emails.
  - Company contacts: same company, email (case-insensitive) and data.
  - Original contacts: same group, email (case-insensitive), active, status and attributes.
  - In all cases, a copy referenced by a prospect is not exact.
- **conflict**: same strategy+name+domain with differing fields, or same company/group email with differing fields.
- **review** (never automatic):
  - same domain, same name and location, similar name stem;
  - shared email across companies or prospects;
  - the same email in different contact groups;
  - a shared WhatsApp phone or user id (different accounts are flagged and never merged).
- The same member set is reported once, by its strongest key.
- A key group larger than 50 is split into parts, and each part keeps the lowest id as canonical. Every member is reported and no part is truncated.
- **quality** (one record each, never archived or linked, dismiss only):
  - Companies: missing name, missing website, invalid domain, missing country, missing state for a US company, no evidence, evidence with no source URL, no legacy import batch and no link in the immutable `okwhip_sourcing_import_evidence_sources` table, excluded without a reason, or a contact email whose domain differs from the company website.
  - Companies, business classification (basic format checks are not business quality): company type unclassified (`unknown` with no manual label), missing industry, missing products; a recorded type / industry / products with no sourced fact for that field (label `fact`, retrieved, and a source URL, an import row ≥ 2 or a multi-source link; `inference` does not count); the company fails its own strategy version's D4 recorded-field conditions (`strategy_mismatch`) or cannot be checked because a compared field is missing (`strategy_unverified`), using `sourcingsearch.RecordedStatus`. Values are compared, not only fields: each sourced fact's value is checked against the recorded value (taxonomy key, case-insensitive). A sourced type or industry fact that says something else is `conflicting_company_type` / `conflicting_industry`; for products, which are many-valued, `conflicting_products` only when no sourced product fact matches (an HS code fact is compared with recorded HS codes, never with product names). The finding lists every existing classification evidence row (`classification_evidence`: id, field, value, fact/inference/unknown label, sourced, verdict `match` / `conflict` / `other_product` / `unrecorded` / `unsourced`). Every classification evidence row is evaluated; the finding displays at most 100, conflicts first, with `classification_evidence_total` and `classification_evidence_truncated`, and the page says when the list was cut. Nothing is inferred, filled in or approved: unknown stays unknown and goes to manual review. Companies and evidence are never overwritten.
  - Company contacts: invalid email, missing email source, verification marked invalid, email domain differs from the company website, or the company is missing.
  - Prospects: invalid email, missing email source, or the company is missing.
  - Original contacts: invalid email or no group.
  - WhatsApp identities: phone not in international format, blocked without a reason, or the company is missing.

AI (optional): a saved, enabled model in the AI center. At most 10 conflict/review findings per request.
- The page selects a model by default: the viewer's last choice if it is still enabled, otherwise the first enabled model. It links to 设置 → AI 模型. With no enabled model it says that AI suggestions are unavailable, and that clean-up and manual review still work.
- Each run has one AI budget, for calls and for tokens. The default is 50 calls and 150,000 tokens. The owner can raise it to at most 1,000 calls and 5,000,000 tokens, but never below what is already used plus reserved (`POST runs/ai-budget`).
- Before a call is sent it is reserved: one call, plus an upper bound on its tokens (the bytes of the system prompt and input, plus 64, plus the 1,024 output cap). Afterwards the reservation settles to the reported usage. Provider usage is untrusted: it settles only when `prompt_tokens` and `completion_tokens` are both present, non-negative, not both zero, the completion is within the output cap, each part and then the sum are within the call's reservation (compared part by part, so a huge value cannot overflow), and `total_tokens` (if reported) equals the sum. Otherwise the call keeps its full reservation as used and is counted as uncertain; nothing is released, nothing goes negative, nothing is retried.
- When the next call does not fit, the run pauses (`ai_paused`). Claimed findings are released and nothing is called. Raising the budget clears the pause; nothing resumes on its own.
- Each finding is claimed before the paid call.
- The output must be JSON with a decision, a confidence, and reasons whose evidence points at existing non-empty fields of the members.
- Text containing an email, phone or URL is rejected.
- A failure is recorded and never retried automatically; the reviewer can retry one explicitly.
- The model never runs SQL, sends, approves, archives or decides.

## Decisions (archive / link / dismiss)
- Archive is a **logical archive in this module's tables** (`okwhip_customer_audit_archive`, one active row per entity).
  - Original rows, sources, notes, strategy versions, history foreign keys, suppressions and WhatsApp consent are never modified or deleted.
  - Later runs skip archived records.
- Archive is refused for:
  - WhatsApp identities and prospects (link only);
  - contacts in different groups or with a different subscription state;
  - copies referenced by a prospect;
  - companies with a prospect or WhatsApp identity.
- Each write re-checks a live administrator twice. The controller checks before the call. The Store checks again as the first step of every write transaction (create, step, cancel, decide, undo, auto-clean, and the AI claim). It share-locks the account, role link and role rows, so a deactivation either is seen there or waits for the commit. The admin is checked again before every paid model call. If it was revoked, the unasked claims are released.
- Order of locks: suppression lock first, then the finding, then the member rows.
- Every member's live fingerprint must equal the scanned one; otherwise the finding becomes `stale`. A company's fingerprint also covers its contacts (email, data, update time) and its evidence (count, ids, data). So a contact or evidence row added or edited after the scan makes the finding stale, even when the company version did not change.
- The finding version must match. Idempotency is per admin key: the same key with a different input is refused.
- Auto-clean applies open exact findings only, one transaction each, keeping the lowest id. It reports `remaining` open exact findings. `done` is true only when none remain, never because a page limit was reached. Each finding uses a deterministic key; a rule refusal moves the finding to manual review.
- Undo deactivates only that action's archive rows and reopens the finding. Because originals were never written, later edits and opt-outs stay as they are; members changed since the action are reported.

## How other modules treat archived records
Archived records are hidden, not removed. Every module checks `okwhip_customer_audit_archive` through the dependency-free package `auditarchive`. If the table is missing, nothing is hidden.

| Where | Effect |
| --- | --- |
| Candidate company list (`sourcing.ListCompanies`) | Archived companies are left out of the list and the total. |
| Company detail contacts | Every contact is still returned, with `audit_archived: true` on archived ones. The page hides those from the list and from the approval picker and says how many are hidden. Write paths still see every contact, so deduplication is unchanged. |
| Strategy search and WhatsApp acquisition pickers | Archived companies are not picked again, so no paid call is spent on a duplicate. |
| WhatsApp identity list and company workspace summaries | Archived identities are hidden. A blocked or opted-out identity is always listed. Workspace totals and task counts still cover every identity. |
| Original contact list (`GetContactsWithPage`) | Archived same-group duplicates are left out. |

These stay unchanged:
- reads by id;
- exports;
- suppression and unsubscribe;
- send eligibility;
- the audit page itself.

After Undo, the record is listed again.

## Import sources in findings
Company findings show where each member came from. The sources are read live when findings are listed; they are not stored in audit tables and are never sent to a model. At most 20 batches are shown per company.

The page uses the most detailed link that exists:
1. `okwhip_sourcing_import_evidence_sources`: the batch, its source rows, and the number of imported facts that are linked to the company and cannot be changed.
2. `okwhip_sourcing_import_members`: the batch and its source rows, when no facts are linked.
3. The legacy `okwhip_sourcing_companies.import_batch_id` column, when the multi-source tables do not exist yet.

File and source names are shown as plain text.

## Request validation
List fields (`kinds`, `archive_ids`, `finding_ids`) carry no GF `max-length` rule, because GF measures the serialized string, not the list. The service bounds them:
- kinds: known and distinct;
- archive ids: at most 50;
- AI finding ids: at most 10.

A real-HTTP test covers this: `internal/controller/okwhip_customer_audit/http_test.go`.

## Boundaries
The HTTP routes are not readonly or public, so neither the 15 read-only tools nor the draft scope can call them. A separate opt-in read-only MCP contract (overview, runs, one run, findings; one-day `codex-audit`/`claude-audit` tokens, issuer must stay admin) is described in [MCP-CUSTOMER-AUDIT.md](MCP-CUSTOMER-AUDIT.md); every write stays in the console. No mail is sent.
