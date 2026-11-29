# W1a delivery validation — 2026-11-30

Production source: `11ab32a58414e9b8d421fac2fd3a0003d5d4080b`. The full Go test source is `d37f3ebbb632f08b6c29c5dfa83c21063d58c66f`; all **737 tracked Go/module files** are identical. The reviewed U5 main baseline `fa002b632f14b9b38e9d64f97814b9fb1061952f` (PR #16) was merged into this release branch; that merge changed only documentation, with zero core/MCP/Dockerfile changes. W2 AI acquisition is excluded.

## New and optimized modules

- Add a WhatsApp manual workspace in the original Chinese console. When enabled, its menu entry is first, before Overview; the other original modules keep their relative order. Owner OK Whip branding, back navigation and original Drag / AI / HTML email authoring remain.
- Associate internal, manually declared channel identities with existing candidate companies. Phone may be blank; manual references are not platform-verified accounts or users.
- Add a manual timeline, unsent text or image-caption service drafts, language labels and versioned follow-up tasks. Images are links only and never automatically loaded. The selected draft tab survives the save/detail-refresh remount.
- Keep WhatsApp consent independent of email validity/subscription. Only the owner can record opt-in or change company association; opt-out and blocking cannot be undone in W1a. Current company exclusion/domain suppression also blocks draft preparation. Unknown consent allows internal service drafts, not messaging.
- Add 14 owner HTTP endpoints and 13 explicitly granted MCP scopes through the same Go validation, version checks, idempotency and audit transaction. MCP cannot opt in, change company association, unblock, send or configure credentials. Existing tokens gain no scopes.
- Preserve `CONTACT_BLOCKED` through the Node transport. Definite version refusals refresh current data and end the old intent; the next user click uses a new key/current version. Unknown network/storage results retain their original key/version, without automatic rewriting.

Metadata remains `manual_workspace`, `not_configured`, `can_send=false`, with official window state `unknown/0/0`. Manual inbound records do not create an official 24-hour window. There is no QR login, account connection, provider request, Webhook, synchronized inbox, template submission or real sending. WhatsApp AI acquisition/filtering is the separate W2 request. [Full W1a contract](WHATSAPP-W1A.md).

## Checked results

| Check | Result | Receipt under `docs/qa/w1a/` |
| --- | --- | --- |
| Go production build / vet | exit 0 / 0 | `go-checks-summary.json` |
| Full twelve-group isolated PG + SDK run | 571 pass events, 33 passing packages, zero failures; 17 internal/manual skips listed | same receipt; delivery independently recomputed counts |
| Final Go source identity | All 737 tracked Go/module files equal tested clean source | `release-source-identity.json` |
| Official SDK HTTP / stdio | 13 successful explicitly granted tools per client, shared-workspace cross-read, service-only drafts | `whatsapp-sdk-real-go-pg.json` |
| Full frontend group before two-file final refinement | 122/122, no failures/skips | `frontend-validation.json` |
| Final related UI/state/SFC tests | 27/27, independently repeated on final source | `release-frontend-checks.json` |
| Final two changed source files ESLint | zero errors/warnings | same receipt |
| Standard TypeScript | exit 2; exactly seven inherited TSX diagnostics, byte-identical to U3b | same receipt; not a green typecheck claim |
| Final normal build / copy and preview build | exit 0; 279 files each; every normal/public/index path and SHA matches | `frontend-validation.json`, `frontend-production-manifest.json` |
| Original styles and new WhatsApp icon | normal/preview each pass all 98 required selectors; 95 icon classes / 28 MDI classes | same validation; image extraction independently checks them |
| Focused production asset privacy scan | no unresolved credential/path/private-file findings; no local preview target/flag | `privacy-scan.json` |

The final two source refinements are menu priority and stable parent `activePane` state. Existing session/version/audit behavior is unchanged; the full earlier frontend run and final targeted run are kept distinct. Normal output uses the approved HTTPS admin return target; the separate local preview is not committed. Original build configuration and dependency manifests/locks remain unchanged.

An early central migration fixture omitted prerequisite U3 tables. Fixture setup was corrected, then the targeted migration rerun and final full clean-source suite passed. Preliminary and final evidence is retained; no failed run is represented as passed. The three abbreviated en/zh/ja private-key placeholders are inherited instructional strings, not secrets.

## Browser acceptance

Native Chrome used original Vue/JWT/Go and isolated PostgreSQL with synthetic data. The owner created a company-linked manual identity (v1, blank phone), saved a note (v2), created a follow-up task (v3) and saved an English service draft (v4). The timeline identified the draft as not sent. PG recorded one identity, one draft and four events; contacts, prospects and provider calls remained zero. The fixture completed PASS in 239.47 seconds, then stopped and cleaned.

The user switched Chrome to another website, so inspection stopped without actions there. **No screenshot of this flow is claimed.** The evidence is `browser-flow.json`, `browser-workspace-ax.txt` and the historical PG snapshot; its `ready=true` does not mean the fixture is still running. The subsequent menu/tab refinements have final source and targeted-test evidence, not an invented additional browser run.

## Independent review

Stage 1/2 code review passed with no unresolved High/Medium findings after the transport-code and definite-rejection fixes above. Independent W1 checks covered 44 UI/state/SFC cases before final refinements, 27 final related cases and default Go tests/compile for service/shared adapter. Final menu ordering and parent tab state were read back separately. Receipt: `review-summary.json`.

## Original Dockerfile image

Built from a clean tracked-only `git archive` of the production source, excluding future W2 work. The original Dockerfile is unchanged from U5. Linux/arm64 compilation uses `CGO_ENABLED=0`, `-trimpath` and `-buildvcs=false`.

- Image: `billionmail-core:okwhip-w1a-local-20261130`
- Image ID: `sha256:49c53c26feb3f8ba87237e163004768234373af0d6cff9c24b2d189e017901ac`
- Built/extracted binary SHA256: `1a17a5876a48e391c68d7df4fe13c4b23e6692172d2dc92e8c14e6fc6c20c07b`
- Source archive SHA256: `5e41060dd57a9e7b792af60fbf7e5bc266d3f68582d66f89f5f61f99cb2a3bd6`

The exact image ID was used to create unstarted extraction containers. All **279** image `core/public/dist` paths and SHA256 values equal the production manifest. Extracted CSS passes all 98 required selectors and includes 95 icons / 28 MDI classes. Containers were removed; the image, mail/WhatsApp entrypoints and compose deployment were never started. Receipts: `image-result.json`, `image-assets-result.json`, `source-archive.json`.

## Remaining acceptance

W1/MCP flags default off. Engineering SDK calls do not prove actual Codex/Claude desktop takeover. Official provider credentials/connection, real events/windows, actual messaging, production host/HTTPS and deployment remain separate acceptance. No real email or WhatsApp message was sent.

Inherited frontend debt remains seven TSX diagnostics, 64 audit advisories and the original 1100px minimum width. No fresh vulnerability-free, narrow-screen or Lighthouse pass is claimed. W2 AI acquisition and official channel integration are separate later deliveries.
