# D1/D2 customer batches and conservative import reuse

Base: `2bec43a7ded3afc76871dc918267eded67cc3890`. Local branch: `codex/customer-batches-import-dedup`. No production changes, messages, real provider requests, public push or deployment were performed in this task.

## Implemented

- Added `customerbatch` task metadata ledger. Singapore date and a shared atomic daily sequence produce names such as `2026-12-01 · Brave · 001`; numbers continue above 999. Origin replay and transaction rollback do not consume another number.
- Registered actual creation of imported-pool searches, persistent discovery, AI jobs, imports, manual companies and UI/MCP ephemeral previews. Existing service idempotency remains authoritative. Preview request IDs are refusal keys: paid I/O and temporary results are never replayed automatically.
- Kept provider result URLs/titles/snippets/contacts out of preview metadata persistence. The pure preview functions still have no database dependency. Only our task inputs, names, status and aggregate counts are recorded. Brave storage-right gating on persistent discovery remains unchanged.
- Added a Chinese original-style **来源批次** tab, date/source/provider/status filters, counts, related-company pagination and read-only task links. Company import provenance shows the generated batch name separately from original source name, terms, collection time, file name and checksums. Temporary previews show their batch name and “临时结果未保存”.
- Added startup historical backfill preserving original IDs, timestamps and failed/partial states. Historical statistics that were not recorded are marked `counts_known=false` and displayed as unknown; they are not invented as successful/zero results. Reads refresh authoritative status but do not create batches.
- Added transaction-level exact import reuse under the existing suppression → sourcing lock order. Reuse requires the same strategy **and version**, matching complete current normalized company/contact/channel content, and a sufficient identity anchor (company domain plus country or a same-domain email). Name-only/phone-only or differing records go to review; a complete duplicate row within the same file may be treated as a technical row duplicate.
- Reuse preserves existing verification/approval/opt-out state, never calls the contact-overwrite path, appends source evidence, links every source row and bumps the company version. Cross-strategy/version records retain their original policy/group relationships. Nothing is physically deleted.
- Added multi-source `okwhip_sourcing_import_members`; evidence writes and WhatsApp acquisition/transfer validate company-owned batch **and row**, including later import sources. A batch's row range alone is not authority.
- Added an explicitly confirmed, owner-UI-only action to create/use a default customs candidate strategy and an isolated future approval group. It grants no contact permission and creates no `bm_contacts`. The import success action opens the candidate development list using that strategy.

## API / MCP contract

- `POST /okwhip/v1/sourcing/batches/list`: `{date,family,provider,status,limit,offset}`. Families: `ai`, `search_engine`, `customs`, `other_import`, `manual`. `operation=local_filter` identifies imported-pool filtering separately from external searches.
- `POST /okwhip/v1/sourcing/batches/companies`: `{id,limit,offset}`; references only, bounded to 50 per page. Ephemeral batches have no saved customer result list.
- `POST /okwhip/v1/sourcing/imports/default_strategy`: `{confirm:true,idempotency_key}`; owner UI only.
- New explicit read scopes: `sourcing_batches_list`, `sourcing_batch_companies`. They are not added to stored tokens or the original remote 15-scope profile. A separately approved remote data-management profile remains an integration task; generic/local explicitly scoped tokens are supported and tested.
- Import preview adds `actions` and `new_count/reused_count/review_count/conflict_count`. Import result adds those counts plus `batch_name`. `count` remains processed source rows, not newly created companies. `company_ids` follows source row order and may repeat for reused rows. Import provenance adds `batch_name`.
- UI preview additionally sends `request_id`; older cached frontend clients should reload after upgrade.

## Validation

All test data are synthetic and each PostgreSQL fixture uses its own nonce schema on the existing local fixture database. No public-schema drop or database/container restart was performed.

```sh
U3_TEST_POSTGRES=true U3_SEARCH_TEST_POSTGRES=true U5_TEST_POSTGRES=true UM_TEST_POSTGRES=true W2_TEST_POSTGRES=true go test ./internal/service/okwhip/sourcing ./internal/service/okwhip/sourcingsearch ./internal/service/okwhip/sourcingai ./internal/service/okwhip/sourcingconsole ./internal/service/okwhip/agent ./internal/service/okwhip/agenthttp ./internal/controller/askai ./internal/service/okwhip/whatsappacquire ./internal/service/okwhip/whatsapptransfer ./internal/service/database_initialization
go build ./...
```

Coverage includes 12 concurrent imports → one company/contact with all 12 sources; simultaneous mixed-source date assignment and replay; Singapore midnight; sequence 1000; transaction rollback; historical failure backfill; same-file technical duplicate versus name-only cross-batch review; strategy-version/group isolation; verification preservation; source-row forgery refusal; explicit MCP scopes and unchanged legacy tokens; provider-payload markers absent from persisted batch records.

Frontend `npm run build` and ESLint on modified files pass. Full `tsc --noEmit` reports seven existing errors in untouched original `message/index.tsx`, `useNormalForm.tsx`, and `useModal.tsx`; it is not claimed green. An extra opt-in `BM4_TEST_POSTGRES=true` full `authz` live-middleware suite also fails its older JWT/session/sending fixture assumptions (401s); this was not suppressed or relaxed. The new explicit batch-scope PostgreSQL HTTP tests pass in `agenthttp`.

## Integration limits and remaining acceptance

- D3 AI customer-wide audit/merge/undo is not part of this commit. It can use `import_members` and the typed batch origin references. Website Cloudflare D1 is outside this PostgreSQL scope.
- The existing 200-evidence / 50-contact search/research/acquisition limits are preserved. Source history is retained; repeated imports can eventually reach those existing bounded-reader limits. No memory/model budget was silently increased and no evidence was deleted to hide the limit.
- Historical task counters not captured by old services remain explicitly unknown. Interrupted ephemeral results cannot be recovered from storage.
- Browser visual acceptance and merged-taxonomy acceptance must run on the combined branch before release. This handoff does not assert production deployment or complete system delivery.
- Taxonomy owns `CompanyInput` / `Filters` / filter v2 and the vocabulary service. This commit only appends import DTOs; complete-content comparison naturally includes future typed company fields.

