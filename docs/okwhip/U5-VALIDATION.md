# U5 delivery validation — 2026-11-30

Production source: `c270c31dd6ec9aa61381ada596b08ad14114b3e4` (U5 functional source `996deed54f2e07ae69ad2cbde0448aac61442f05` plus corrected generated styles, emitted-style smoke and three Chinese finding labels), based on fork `okwhip/main` at `e1e8778f47fadb39387512bc5e78a5107b1d3530` (U3b, PR #15). Delivery changes are documentation and receipts only. Parallel W1 WhatsApp work is excluded from the clean source archive, frontend build and image.

## New and optimized modules

- **New customer-assessment tab:** select a strategy/version and up to 50 companies from its imported pool. A company-detail entry preselects the company and current strategy without starting a job. The original Chinese navigation, original email modules and Drag / AI / HTML authoring remain.
- **Shared keyword/parameter screening:** `filter_result` uses U3b's `EvaluateCompany` directly. Include/exclude keywords and recorded customer parameters are evaluated before research and after new evidence. Known mismatches stop research; unknown and unsupported conditions remain explicit. AI inference never overwrites recorded strict parameter values.
- **Conditional public-web research:** an independently enabled research mode uses the original supplier/model settings, guarded direct public HTTPS and bounded homepage/contact/about or owner-supplied URLs. Quotes and URLs are validated before sourced evidence is saved; classification is inference. No cloud fallback or model-chosen tools/URLs are added.
- **Explainable assessment:** food-business fit, purchase signal and evidence confidence are separate cited dimensions; there is no opaque total score. Unknown recorded identity stays unscored as a buyer even if a model infers buyer identity. New public emails remain unverified and require owner review.
- **Durable progress and actual cancellation:** queue/status/results, versioned cancellation, conservative token reservation and separately reported provider usage. Failed/uncertain attempts keep their reservations and stop further calls; interrupted running jobs never automatically resume and recharge.
- **Five opt-in MCP actions:** start/get/result/cancel/metadata share Go services with the owner UI. Current roles, token scopes and revocation are checked; old tokens gain no new scope. Research source writes also recheck switches, active strategy and run/cancel/worker state in the source/audit transaction.

`screen` explicitly means `rules_only` with zero model calls; `research` requires a configured original model, research enabled and `web` allowed by the strategy. Configuration metadata does not prove provider connectivity or account permission. See [the full contract](SOURCING-AI.md).

## Backend and MCP engineering validation

The clean committed source passed the production Go build and vet (exit 0 / 0). The full suite enabled all eleven isolated PostgreSQL fixture groups and the official SDK fixture. Final results are **525 test/subtest pass events, 31 passing packages, zero failures**, with 17 internal fixture/manual skips listed in `go-checks-summary.json`. The release independently recomputed these counts from the raw events and compared every tracked Go/module file with the tested clean source.

The first full run lacked the built Node MCP transport artifact in its clean archive. Three SDK fixtures failed for that harness omission; this was not a green first run. Node 24 `npm run build` then passed in the same archive without source changes, and only the affected `agenthttp` package was rerun successfully. Final counts replace that package's initial events rather than counting the retry twice. Initial failures remain in `go-checks-initial-summary.json`, and both log fingerprints are retained.

Official SDK engineering clients used real Go/PostgreSQL over both HTTP and stdio: five successful AI tools per client, other-client refusal, missing-model no-queue, idempotent retry and queued cancellation. Receipt: `ai-sdk-real-go-pg.json`. These clients are not the actual Codex or Claude desktop applications. Research/model transport tests use synthetic responses; no real provider account or model request is claimed.

## Frontend and source identity

| Check | Result | Receipt under `docs/qa/u5/` |
| --- | --- | --- |
| Node runtime | 24.14.1 | `frontend-checks-summary.json` |
| Frontend QA | 78/78, zero failures/skips | same receipt |
| Changed-file ESLint / Prettier | exit 0 / 0 | same receipt |
| Standard TypeScript | exit 2; exactly seven diagnostics, byte-identical to U3b baseline | same receipt; not a green typecheck claim |
| Final frontend source identity | All 640 tracked frontend files equal the checked worktree and clean archive | `frontend-source-identity.json` |
| Normal production build / copy | exit 0 / 0; all 276 file paths and SHA256 values identical | `frontend-production-manifest.json` |
| Owner branding | Authorized OK Whip SVG unchanged | same manifest |
| Focused public-asset privacy scan | No unresolved credential/path/private-file findings | `frontend-privacy-scan.json` |

The normal build used `rsbuild.config.ts` and the approved `https://okwhipwholesale.com/admin/overview` return target. Its compiled assets contain neither the fixture return target nor `ADMIN_RETURN_LOCAL_PREVIEW`. The independent `qa/local-preview/rsbuild.config.ts` build produced 276 local-preview files, which are not committed. Production and preview assets were not mixed.

### Emitted-style regression and repair

The first isolated build returned success but emitted no UnoCSS icon or layout rules. Its whole-directory `node_modules` symlink made Rspack resolve the virtual `uno.css` module under the shared dependency directory, so unplugin's virtual-module prefix no longer matched. The first output was superseded before the Ready PR; the PR tip and final image contain the repaired assets. No defective build was deployed.

The repaired build uses a real local `node_modules` directory with individual dependency links, and local `.virtual`/`.cache` directories. Original `rsbuild.config.ts`, `uno.config.ts`, dependencies and design rules are unchanged. Both final normal and preview builds contain all **94 original icon selectors**, including **27 MDI selectors**, and pass all **98 required icon/layout selector checks**. The actual defective first build fails the new smoke with all 98 missing. Receipt: `production-styles.json`.

After a build, run:

```sh
node qa/check-production-styles.mjs dist
node qa/check-production-styles.mjs dist-local-preview
```

The checked baseline may change for an intentional reviewed UI change; it must not be weakened to accept a missing style layer. The assessment labels for shipment count, source evidence and inferred identity are also explicitly Chinese.

The three abbreviated en/zh/ja private-key placeholder strings are inherited instructional examples, not private keys; each was compared with the U3b source. Dependency manifests and lockfiles are unchanged. The inherited frontend audit still has 64 advisories: 1 critical, 28 high, 31 moderate and 4 low. No fresh vulnerability-free claim is made.

## Browser acceptance

Native Chrome exercised the original Vue UI through real JWT/Go and isolated PostgreSQL with three synthetic companies. A `screen`/`rules_only` job used `bakery` plus `US`, completed 3/3, matched the sourced bakery buyer, stopped the known keyword mismatch while leaving its unknown identity unscored, and excluded the freight forwarder. There were zero webpage/model calls, original contacts or prospects. The unconfigured model state was visible; no real-model browser run is claimed.

The functional fixture completed PASS in 278.39 seconds. After the style repair, native Chrome separately rechecked the original sidebar/header icons and spacing, OK Whip branding and back link; that fixture completed PASS in 41.37 seconds. Both fixtures were stopped and cleaned. The `ready=true` PostgreSQL snapshot describes the historical fixture, not a server still running.

Receipts: `browser-flow.json`, `browser-pg-live-status.json` and `browser-assessment-ax.txt`. Original screenshots remain local because their browser chrome contains unrelated tabs/bookmarks; `local-evidence-sha256.json` records their fingerprints rather than publishing those images.

## Independent code review

Stage 1/2 code review passed with no unresolved High/Medium findings after two Medium fixes: inferred identity no longer promotes an unconfirmed company to buyer scores, and source writes recheck the research switch plus active strategy in the transaction. The guard regression uses valid evidence, a successful active control and precise error assertions, so it cannot pass merely because input validation rejects the request. Receipt: `review-summary.json`.

## Original Dockerfile image

The Linux/arm64 build uses a clean `git archive` of the production source, not the parallel working tree. `Dockerfiles/core/Dockerfile` is unchanged from base. Compilation uses `CGO_ENABLED=0` and `go build -trimpath -buildvcs=false`.

- Image: `billionmail-core:okwhip-u5-local-20261130`
- Image ID: `sha256:ac33570744aef161d96a9feaa46b54e70ce73aebc8b38e564877d4d47ab86a59`
- Built and extracted binary SHA256: `84d0ef8e445baf2023aad77859d8c252e464264b6bacc5451c250be41a31e458`
- Source archive SHA256: `f71cdc2ac50864230f08b5a346482ac7d65f5144bcbb0de191fd688ac766ad0a`

Unstarted containers were used only to extract files, then removed. The final image was addressed by its exact ID and all **276** files under `/opt/billionmail/core/public/dist` were extracted: every path and SHA256 equals the production manifest. The extracted CSS also passed the 98-selector smoke with all 94 original icons / 27 MDI classes. This confirms the corrected assets are actually in the final image, independently of the unchanged binary hash. No mail entrypoint, SMTP stack, compose deployment or real messages were run. Receipts: `image-result.json`, `image-assets-result.json`, `source-archive.json`.

## Acceptance boundaries

Real configured-provider/model use, actual Codex and Claude desktop MCP takeover, production host/HTTPS and deployment remain separate acceptance. Official SDK clients and synthetic model seams are engineering evidence. U5, research and MCP remain off by default; existing credentials gain no new scope.

The inherited original UI minimum width is 1100px. No new 375px/768px responsive or Lighthouse pass is claimed. The N2O entry PR #118 still requires the real console URL. W1 WhatsApp, multilingual authoring improvements and live account configuration are not claimed completed by this PR.
