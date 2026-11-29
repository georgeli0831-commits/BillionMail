# W2 WhatsApp acquisition validation — 2026-11-30

Product source: `48de0d29aa65e6e2ab7ee2742895af0c826ba9fa`. Release product cherry-pick: `d90263d2be888ad2b556ab055aef5f6f021c1d18`, based on the actual reviewed fork branch `okwhip/main` at `c9415a395cd1db6cc958f84eccc26bee737bc492` (PR #17). All 790 Go/module files match the final 649-pass runner, clean source archive and release tree by SHA-256. Core, MCP and Dockerfiles are byte-identical to the frozen product source; the release keeps previously reviewed W1 documentation from main.

## New modules and optimized flows

- Add “AI 获客与筛选” inside the existing first-position WhatsApp area. Reuse the existing keyword, country/region, company type, industry, size, purchase and evidence filter engine. Add channel availability, source reference, linked manual identity and follow-up conditions. Matches and unknowns remain separate.
- Add source cards and immutable local suggestion snapshots with actual counts, bounded pagination and signed cursors. Read real W1 identity/task summaries; display at most ten identities while counts cover all linked records. Ordinary phone numbers never become WhatsApp accounts or links.
- Extend the existing customs/file import with four optional phone/link/source columns. Preserve original declarations, actual batch/row ownership and time. Import references do not establish publicness, account validity or consent.
- Extend shared AI assessment with an explicit WhatsApp research target using the original saved model configuration, current authorization, source restrictions, cancellation and budgets. Selecting a company opens the form without starting research. Copied findings retain their quotes and source times. No fallback cloud model is added.
- Add an owner-only confirmation flow to create a pending manual identity with consent unknown and an immutable contact-source record. Source/version and existing opt-out/blocking are checked inside the W1 identity transaction. MCP cannot perform this transfer.
- Add three explicitly granted MCP query scopes for local snapshot start/get/results. Existing tokens gain no permissions. The official SDK HTTP and stdio fixtures cross-read the same snapshot; actual Codex/Claude desktop takeover is pending.
- Fix review findings: keep email opt-out separate from WhatsApp screening; retain known country/type mismatches when evidence truncates; preserve company/batch/row ownership; restore manual recovery after failed assessment entry; keep historical WhatsApp references text/copy-only even when read through the email assessment form.

## Original design retained

The original Chinese console layout, sidebar, owner logo and back-to-admin entry remain. WhatsApp stays first and the manual workspace remains the default tab. Original email marketing, templates, contacts, domains, mailbox, SMTP, logs, settings and Drag / AI / HTML authoring are retained. W2 adds no replacement email editor, SMTP transport or chat sender. Original Rsbuild/UnoCSS configuration, dependencies/locks, Dockerfile and upstream license notices are unchanged.

## Verification

| Check | Result and evidence |
| --- | --- |
| Full Go build / vet | Exit 0 / 0; [summary](../qa/w2/go-checks-summary.json) |
| Full Go tests | 649 passing test events across 35 passing packages, zero failures, 17 explicitly manual fixtures skipped; independently recounted from raw JSON |
| Initial full attempt | 643 passes plus a focused asynchronous fixture ordering failure. Original logs are preserved; deterministic fixture correction and the final full rerun are disclosed in the summary |
| Final frontend | Node 24; 181/181 tests, zero skipped; 52 changed files lint clean. [Frontend evidence](../qa/w2/frontend-validation.json) |
| Shared UI review | Four Medium findings fixed; intermediate independent 177 tests plus 40 real SFC compilations. Actual Assessment compiled setup assertions prove manual recovery, cross-target reference protection and zero automatic starts; these are not browser rendering tests |
| TypeScript | Standard tsc still exits 2 with the same seven inherited errors, byte-identical to W1 baseline; no false green claim |
| Production / preview styles | 280 files each; production/public manifest path and SHA equality; 45 CSS files, 98 checked selectors, 95 icon selectors, 28 MDI selectors; all present |
| Engineering MCP | Three W2 tools succeed over both official SDK transports; shared-snapshot cross-read, no identity creation, no provider connection. [W2 SDK](../qa/w2/acquisition-sdk-real-go-pg.json) |
| Browser | Fresh in-app browser, real Vue/Go/JWT/isolated PostgreSQL; 246.55 seconds, PASS, fixture stopped and lease released. [Flow](../qa/w2/browser-flow.json) |

The real browser retained the original owner logo/back link/first WhatsApp menu. Bakery + US + cited WA link scanned three companies and returned one match, one failed and one excluded. Source quote/time expanded; zero wa.me/WhatsApp chat hyperlinks were present. Selecting AI preparation left zero runs; explicit local screen succeeded for target WhatsApp without external/model/token use. Owner transfer created one pending manual identity with consent/window unknown; draft save kept its tab and a manual follow-up was recorded. The old snapshot retained zero identities/tasks, while a new linked/open snapshot showed one each. Changing the country to CA returned zero matches, two failures and one exclusion; restoring US restored the match. Final synthetic database state had five acquisition snapshots, one rules run, one identity, one draft, three events and one transfer, with zero original contacts/prospects/provider connections. The saved ready/status object is a capture snapshot, not a currently running service.

![Original console with WhatsApp keyword filters, synthetic local acceptance](../qa/w2/whatsapp-acquisition-filters.png)

The local bounds tests cover 1001 companies scanning only 1000, large evidence pools stopping within 8 MiB, 201 evidence records producing explicit incompleteness, abnormal email overflow refusing atomically, identity/task counts beyond the display cap, HMAC tampering/cross-run refusal, idempotent concurrent requests and audit failure rollback. Central tests additionally cover valid owner sessions, explicit scope grants/live revocation, unavailable-provider refusal, queued cancellation, atomic identity/source transfer, concurrent blocking and idempotency namespaces.

## Original Docker image proof

The image was built from a clean `git archive` of the frozen source, using the original `Dockerfiles/core/Dockerfile`. It was never started. No mail entrypoint, compose stack or deployment ran.

- Archive SHA-256: `51e80e5696147d68a34ff9da4083c04feebdfc17d7ceeef048552c0f0b6afe3b`.
- Image: `billionmail-core:okwhip-w2-local-20261130` / `sha256:a238344ec163136c0fae51585a2292c84e3318783f7cff8272e2cbd51db4c7c9`.
- Built and extracted Linux arm64 binary SHA-256: `96cab6af70128dd38c044e9fe42d96ecb790629bace50240821635976e62971a`.
- From that exact image ID, all 280 files under `/opt/billionmail/core/public/dist` match the production manifest by path and SHA-256. The extracted CSS passes all 98 checks. Extraction containers were removed without starting them.

[Source identity](../qa/w2/release-source-identity.json), [archive](../qa/w2/source-archive.json), [image/binary](../qa/w2/image-result.json), [actual image assets](../qa/w2/image-assets-result.json), [scope/privacy](../qa/w2/privacy-scope.json).

## Limits and rollout state

W2 is default OFF and requires W1/U3/U1/BM4. Local filtering works without U5 or a paid search provider; research additionally requires U5/research enablement, configured original models, current permissions and budgets. No real model, provider, paid source, production database, WhatsApp account, outbound email or message was used for these tests. This release is not deployed.

The existing seven TypeScript errors, prior dependency audit debt (64 reported issues; lockfiles unchanged) and original roughly 1100 px console minimum width are inherited. No mobile-width/Lighthouse or fresh clean dependency-audit result is claimed. One reviewed viewport-only in-app screenshot with synthetic data is published; native screenshots with unrelated browser tabs/bookmarks stay local. Actual desktop MCP control, production hosting/HTTPS, provider credentials, official WhatsApp integration and delivery remain separate acceptance steps.
