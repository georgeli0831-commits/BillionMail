# U3b delivery validation — 2026-11-30

Source commit: `0321805b650a4e0e7e3686b3cf45f8cf3f743418`, based on fork `okwhip/main` at `e3ecd63796ec4e2f3ad3a54f2d486d958a8d259e` (U3a, PR #14). This delivery commit adds only validation documents and compact receipts. Future U5 research/model and W1 WhatsApp work is excluded.

## Included changes

- Keep the original Chinese BillionMail console, sidebar structure, full original modules and Drag / AI / HTML email authoring. Add AI Center keyword search within that layout.
- Search imported candidates using include-all, include-any, exclude, exact/fuzzy keywords and country/state, company type, industry/size, purchase product/date/HS/count, website/email and evidence parameters. Runs retain immutable strategy/filter snapshots and signed pagination. Unknown and unsupported conditions remain visible; recorded HS codes are literal comparisons, not verified tariff classifications.
- Add guarded official Brave discovery with a durable queue, one possible provider request per run, configuration/storage-rights checks, live authorization and idempotency. Public results remain unverified webpage leads; they do not automatically create companies, contacts, prospects or emails. Provider country is a localization hint, with default US disclosed when omitted.
- Add six explicitly granted MCP search scopes using the same Go services and snapshots as the UI. Existing credentials acquire no new scopes. All new search/MCP switches remain off by default.
- At the owner's 2026-11-30 request, use the existing authorized OK Whip SVG in the sidebar, login and favicon/title. Its bytes are preserved; upstream AGPL, copyright and source link remain.
- Clarify that MCP import provenance is an agent declaration rather than owner rights approval. Add guarded source-fetching primitives for later research; no U5 model job is included.

Feature details: [local search](SOURCING-SEARCH.md), [external discovery](SOURCING-DISCOVERY.md), [source fetching](SOURCING-WEB.md).

## Verified results

| Check | Result | Compact evidence |
| --- | --- | --- |
| Full Go build / vet | exit 0 / 0 | `docs/qa/u3b/go-checks-summary.json` |
| Full Go + isolated PG + official SDK | 472 test/subtest pass events, 30 passing packages, zero failures | same receipt; 17 internal fixture/manual skips are listed |
| Source identity for Go checks | All 657 tracked Go/module files equal the tested staged source | same receipt |
| Focused new backend integration | 88 pass events, 7 packages, zero failures | `backend-integration-summary.json` |
| Official SDK HTTP / stdio | Four successful local tools and two unconfigured discovery refusals per transport; cross-read and idempotent retry | `search-sdk-real-go-pg.json` |
| Frontend regression | 58/58 | `verification-summary.json`; log fingerprint in `local-evidence-sha256.json` |
| MCP transport regression | Node 24, 16/16 in integration validation | same summary; actual desktop acceptance remains open |
| Normal frontend production build / copy | 273 files; every committed file SHA256 matches the production manifest; owner SVG identical | `frontend-production-manifest.json` |
| Changed-file ESLint / formatting | exit 0 / 0 | `verification-summary.json` |
| Focused public-assets privacy scan | No unresolved credential/path/private-file findings | `privacy-scan.json`; inherited abbreviated private-key placeholders reviewed against base |

The independent Stage 1/2 code review passed after fixing two Medium findings (frozen discovery filter/pagination/budget display and provider default-country disclosure) and one Low HS-label issue. No High or Medium finding remained. Code review does not substitute for live provider or desktop acceptance.

The full Go run enabled the ten isolated PostgreSQL fixture groups and the official SDK fixture. It completed in 72.08 seconds; build and vet took 4.89 and 1.43 seconds. Skipped child fixture entry points are exercised by their parent tests; browser and actual-desktop entries need separate acceptance. This delivery reuses those results after checking source identity rather than rerunning the entire suite for documentation.

## Browser import and local search

The original Vue UI used real JWT/Go and isolated PostgreSQL with synthetic data. Chrome's native file picker selected a three-row CSV, then the UI mapped columns, previewed and imported all three candidates. With email verification absent, approval remained disabled. A clearly labelled `SYNTHETIC-QA-NOT-REAL-VERIFICATION` test checker record then allowed UI owner approval of one synthetic buyer, producing one original contact and one prospect. This is **not** actual email verification.

The UI searched `bakery` plus `US`: three scanned, one matched, one unknown and one excluded. External discovery was disabled because no provider was configured. The fixture was stopped and cleaned after acceptance. Receipts: `browser-flow.json`, `browser-pg-live-status.json`; local UI screenshot/log fingerprints are recorded in `local-evidence-sha256.json`.

## Original Dockerfile image

The image uses a clean `git archive` of the source commit; parallel untracked U5/W1 sources are excluded. The original `Dockerfiles/core/Dockerfile` is unchanged from base. The Linux/arm64 build used `CGO_ENABLED=0`, `go build -trimpath -buildvcs=false`.

- Image: `billionmail-core:okwhip-u3b-local-20261130`
- Image ID: `sha256:68b62df8704d3b659a2249805ad5c279d71323dde41514fc394324c9c389292d`
- Built and image-extracted binary SHA256: `df98eb8c9f6472b25fddda208f4425fd589db331a74f71ec6170031bc537ef01`
- Source archive SHA256: `24b8fabe42df00203e61254e8db14c31b7400e111d732c30b91a2d1d0bdaee9b`

Only an unstarted container was created to extract and compare the binary, then removed. The mail entrypoint, SMTP stack and compose deployment were never run. Receipts: `image-result.json`, `source-archive.json`.

## Remaining acceptance and inherited debt

- No real Brave key/account, live provider connectivity, storage agreement or real-model generation has been verified. Search configuration status is not connectivity or license verification.
- Official SDK fixtures prove engineering HTTP/stdio integration, **not actual Codex and Claude desktop MCP access**; that remains pending.
- Standard TypeScript still reports seven inherited diagnostics in three original TSX files. The build is successful, but the typecheck is not green.
- The inherited frontend audit has 64 advisories: 1 critical, 28 high, 31 moderate and 4 low, including `form-data@4.0.2`. The dependency lockfile is unchanged in this PR. A separate hardening change is needed before production release; this PR is not an audit-clean claim.
- The original UI retains its inherited 1100px minimum width. No 375px/768px responsive pass or new Lighthouse pass is claimed.
- No production server/HTTPS console or deployment is verified. The N2O single-entry PR #118 remains dependent on the real console URL. No real email was sent and no real customer data was used.

This PR is ready for scoped code review. Merge, production release, actual desktop takeover and future WhatsApp/U5 acceptance are separate outcomes.
