# U3 客户开发实现契约

Authority: owner 2026-11-29 request; Claude messages 156/158. Original Chinese Vue shell, logo, all original modules and editors stay. Postgres owns outreach; no D1 double write. New features default off. No mail is sent by this work.

Owner update 2026-11-30: replace the displayed console/login logo and favicon
with the existing authorized OK Whip vector; preserve the original layout and
modules. WhatsApp is a separately requested W1 delivery, not part of the U3b
search implementation or an already-connected channel.

## Delivery tasks

1. U3a: versioned strategies; bounded CSV/XLS/XLSX mapping/preview/confirmed candidate import; candidate detail/evidence/contact/identity/exclusion; merge suggestions only; owner-confirmed contact+prospect approval; MCP uses same service. One PR based on fork main, after UM merge.
2. U3b: shared versioned keyword/filter schema, saved presets and explainable search over imported companies; external official search adapter and direct source fetching. Provider unavailable/unconfigured/storage-rights missing is explicit, never synthetic results.
3. U5: conditional AI research and explainable screening, original supplier/model settings reused, direct guarded transport, durable runs and actual cancellation/budgets. Separate PR.
4. Review, functional/PG/concurrency tests, frontend and image builds; Claude merges completed work. Production deployment needs real host and HTTPS console; N2O PR118 remains held until target exists. MCP stays OFF pending actual dual desktop verification.

## Ownership

- Backend worker: only new `core/internal/service/okwhip/sourcing/` package and its tests. Own DTO types, schema, Store functions. No existing shared files.
- Frontend worker: new `src/views/outreach/sourcing/`, `src/api/modules/sourcing.ts`, `src/types/sourcing.ts`; parser/vendor/dependency changes, new frontend tests. No router/sidebar/AppHeader/store capability shared edits.
- Root: controllers/API route registration, startup and version/capability integration, console authz wrapper and MCP catalogue/scopes/dispatch, recursive strict JSON, shared UI integration, validation/review/release.

Workers are not alone; preserve others' changes. No automatic commit/push unless assigned.

## U3a JSON and Store contract (snake_case)

`StrategyConfig`: `group_id` integer >0; `products`, `buyer_roles`, `exclusions`, `allowed_sources`, `required_fields` string arrays (20 entries, 100 chars each); `max_companies` 1..1000; `max_queries` 1..100; `max_pages` 1..100; `max_model_calls` 0..100; `max_tokens` 0..1000000; `review_mode: "owner"`; `filters` object below. `Strategy`: id, version, name (1..100 chars), status active/archived, config, created_at, updated_at. Config edits create immutable versions; copy is client create from prior config. Group must exist on save and approval.

`Filters` schema_version 1: `include_all`, `include_any`, `exclude` arrays of `{term, match: exact|fuzzy}` (20 terms/list, 100 chars/term); `countries`, `states`, `company_types`, `industries`, `size_bands` arrays; `purchase: {from: "YYYY-MM-DD"|"", to, products: string[], hs_codes: string[], min_shipments: integer>=0}`; `website`, `public_email`: any|required|missing; `min_evidence_completeness`: 0..100. All fields explicit; empty arrays mean unrestricted. Exact means case-insensitive literal phrase; fuzzy means documented simple stemming/close variants, not an LLM promise. U3a persists validated filters; U3b executes and reports applied/unsupported. Never guess HS classifications.

`CompanyInput`: name, domain (bare normalized public domain or empty), country, state, entity_role buyer|forwarder|broker|unknown, company_type (importer|distributor_wholesale|foodservice_supplier|bakery|cafe|restaurant_group|dairy_dessert|other_food|unknown), industry, size_band, products, hs_codes, shipment_date (ISO date or empty), shipment_count (>=0), notes. Missing information stays empty/unknown. `Company`: id/version, strategy_id/strategy_version, all input fields, status candidate|review|approved|excluded, exclusion_reason, prospect_id, created_at/updated_at. Domain NOT unique. `CompanyDetail`: company, evidence[], contacts[], merge_suggestions[]. Candidate list supports strategy_id/status/query, limit1..50/offset, plus total.

`EvidenceInput`: field, value, kind customs_shipment|web_page|listing|open_data_row|owner_note, source_url (HTTPS or empty), import_batch_id/import_row optional, retrieved_at (Unix seconds), excerpt <=1000 chars, label fact|inference|unknown, basis_evidence_ids[]. Fact must have source URL or batch/row; inference requires existing same-company evidence ids. Source must be rendered as text/link only. Evidence id and timestamps server-generated.

`ContactInput`: name, role, email, email_source_url, email_source_kind company_site|official_listing|owner_entered|vendor, verification_status none|valid|accept_all|unknown|invalid, checker, checked_at Unix seconds. Valid requires checker+time and a source; imported emails start `none` regardless any file value. No guessed email or SMTP probe. Approval requires source + valid; accept_all/unknown stays review. Suppression is independent of validity.

`ImportInput`: strategy_id, strategy_version, source_kind customs|open_data|trade_show|directory|vendor|manual, source_name, terms_note, terms_confirmed true, file_name, client_declared_sha256 (64 lowercase hex for file import; empty MCP), columns string[] (1..60), mapping `{field: column_index}` (allowed CompanyInput fields plus email/email_source_url/contact_name; name required), rows string[][] <=1000 data rows, each <=60 columns/cell<=2000 chars; each row must match columns length; total canonical payload<=4MiB; retrieved_at Unix seconds. Trusted `Actor.Source` is browser_file or mcp_rows, cannot be claimed by input. Preview validates all rows, returns count + up to20 samples + row-numbered errors + duplicate suggestions, no durable writes. Commit revalidates, atomic candidate/evidence/contact/import/audit creation; no contact group row. Invalid rows abort batch with bounded row numbers, no raw values in error/log. File SHA is client-declared; server separately computes canonical_payload_sha256. Rows use physical data index+2, explicitly client declared for files. Imported emails none (no fabricated verification).

`Actor`: ID int64, Label string (trusted UI/MCP), IdempotencyKey string, Source string (trusted adapter); AfterTx func(context.Context,gdb.TX,any) error invoked in same mutation transaction incl idempotent replay, for MCP audit FinishTx. Every write idempotent by actor+key, SHA of action/input; different payload same key is conflict. Expected version required for company/strategy changes. No request-time DDL. Audit with trusted actor, action, hash, bounded JSON result and time atomic.

Store methods: NewStore(db); ListStrategies(ctx,limit,offset); GetStrategy(ctx,id,version[0=current]); CreateStrategy(ctx,name,config,actor); UpdateStrategy(ctx,id,expectedVersion,name,config,status,actor); ListCompanies(ctx,strategyID,status,query,limit,offset); GetCompany(ctx,id); CreateCompany(ctx,strategyID,strategyVersion,input,actor); UpdateCompany(ctx,id,expectedVersion,input,actor); ExcludeCompany(ctx,id,expectedVersion,reason,actor); AddEvidence(ctx,companyID,expectedVersion,input,actor); AddContact(ctx,companyID,expectedVersion,input,actor); PreviewImport(ctx,input,actor); CommitImport(ctx,input,actor); Approve(ctx,companyID,expectedVersion,contactID,confirmed,actor). Mutations return updated detail/result; strategy returns Strategy. Exact Go signatures can use named typed inputs but keep public JSON stable; publish types first for root integration.

Approval only trusted UI/owner wrapper, never MCP. Transaction lock order suppression shared lock -> candidate -> chosen original bm_contacts row; reject active=0 (never reactivate), suppressed address/domain or check error, unverified/no source email, forwarder/broker/unknown, excluded company, stale group/strategy/version. Contact/prospect/audit all atomic, no real queue rows. Merge suggestions only, no merge mutation in U3a.

## HTTP paths (POST under `/api/okwhip/v1/sourcing/`, admin authenticated)

`strategies/list` {limit,offset}; `strategies/get` {id,version}; `strategies/create` {name,config,idempotency_key}; `strategies/update` {id,version,name,config,status,idempotency_key}; `companies/list` {strategy_id,status,query,limit,offset}; `companies/get` {id}; `companies/create` {strategy_id,strategy_version,company,idempotency_key}; `companies/update` {id,version,company,idempotency_key}; `companies/exclude` {id,version,reason,idempotency_key}; `evidence/add` {company_id,version,evidence,idempotency_key}; `contacts/add` {company_id,version,contact,idempotency_key}; `imports/preview` and `imports/commit` {import: ImportInput, idempotency_key(commit)}; `companies/approve` {id,version,contact_id,confirm:true,idempotency_key}. All errors bounded Chinese messages and stable codes, no raw DB/customer values. Limits enforced independently of UI. New U3 enabled capability required, flag dependencies U1+BM4.

## Frontend parser

Official SheetJS CE 0.20.3 tarball, integrity in pnpm lock, full build self-hosted; Apache-2.0 LICENSE/notice. CSV/XLS/XLSX Worker. 5MiB file, <=10 sheets, <=1000 rows, <=60 cols, <=2000 chars/cell, 10s terminate; ZIP directory declared expansion/count/ratio preflight. Whole-file parsing is NOT a hard browser-memory guarantee. Selected sheet only, sheetRows1002 sentinel, no silent truncation; cellHTML/formula/VBA/files false, WTF true; cached formula text only, no code execution. Plain text rendering; never innerHTML/sheet_to_html. Actual valid legacy XLS + corrupt sample test before claiming support. Browser SHA is client-declared. UI no raw data logging. Source and rights confirmation, mapping and preview before import click; import does not approve prospects.

## MCP

Strategies list/get/create/update; candidates list/get/create/update/exclude; evidence add; contacts add; import_rows preview/commit use identical bounded Import service with trusted source mcp_rows. Owner approval/delete/merge/send/settings not exposed. Root extends Go action/scope policy, token count limits, generated catalogue, dispatch and Vue MCP scopes together. Node transport remains pure forwarding. New scopes are opt-in per-client; existing tokens gain nothing. Real desktop status remains pending.
