# AI 审查客户数据（customeraudit）

Okwhip modification, 2026-12-01. Owner: Claude. Package `core/internal/service/okwhip/customeraudit`, admin API `/api/okwhip/customer-audit/*`, page 客户开发 → AI 审查客户数据.

## Scope
PostgreSQL only: `okwhip_sourcing_companies` (candidates), `okwhip_sourcing_prospects`, `okwhip_sourcing_contacts`, original `bm_contacts`, `okwhip_whatsapp_identities`. Website D1 inquiries are **not** synchronized in this round; the page says so.

## Runs (snapshot cursor)
- Create freezes, per kind, `max(id)` and the real `count(*)` in scope. Rows created later are not part of the run.
- `step` processes one cursor page (500 rows), then pairs key groups (200 per page). The UI repeats until `completed`.
- Counters: total, processed, skipped (already archived), duplicates, conflicts, reviews, failures, AI calls/failures/tokens.
- Full = all kinds and no filter. Filters: strategy, import batch (also `okwhip_sourcing_import_members` when that table exists), company status, contact group, created range. A kind that cannot honour a filter is skipped and reported (`filter_not_applicable`); the scope is never widened.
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

AI (optional): a saved, enabled model in the AI center. At most 10 conflict/review findings per call.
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
- Each write re-checks a live administrator.
- Order of locks: suppression lock first, then the finding, then the member rows.
- Every member's live fingerprint must equal the scanned one; otherwise the finding becomes `stale`.
- The finding version must match. Idempotency is per admin key: the same key with a different input is refused.
- Auto-clean applies open exact findings only, one transaction each, keeping the lowest id. Each finding uses a deterministic key; a rule refusal moves the finding to manual review.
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

## Boundaries
No MCP tool reaches these routes. The routes are not readonly or public, so neither the 15 read-only tools nor the draft scope can call them. No mail is sent.
