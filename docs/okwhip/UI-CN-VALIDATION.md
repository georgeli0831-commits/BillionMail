# U0 validation — 2026-11-29

Baseline: fork `okwhip/main` at `c74a02167809c09c00cb8d2ea5ec046b269b9805`.
Validation uses synthetic fixtures and isolated local PostgreSQL schemas only.
There was no production deployment, real mail, external AI generation or real
customer/account connection.

## Passed

- Node 24.14.1 / pnpm 10.32.1, original frozen lockfile: production build,
  `build-for-git.js` asset copy and separate loopback preview build pass.
  The production output and checked-in `core/public/dist` match byte for byte.
- Changed Vue/TypeScript sources pass ESLint; independent Vue SFC compilation
  reports no errors. Original package manifest and lockfile are unchanged.
- Three Node language-preference tests pass, including all five supported
  choices and unavailable browser storage. Five Python fixture boundary tests
  pass, including the write refusal and foreign Host/Origin cases.
- `go build ./...`, `go vet ./...` and the full synthetic PostgreSQL-enabled
  test suite pass: **192 pass events including subtests, 10 passing packages,
  zero fail events**. Seven outer fixture entry tests intentionally skip; their
  parent tests execute the subprocess fixture cases. Packages with no tests
  are not counted as passing test packages. [Machine summary](../qa/ui-cn/go-checks-summary.json).
- The new actual HTTP/PG language test proves fresh/blank preference returns
  Chinese despite an English browser header, performs no implicit preference
  write, preserves existing English/Japanese choices and precedence, and falls
  back to Chinese on a lookup error. A Go overlay restoring only the old
  function makes the same regression fail (`got en, want zh`).
- Following Claude's review, real English/Chinese language packs are loaded in
  an isolated actual-controller HTTP/PG regression. API-key single/batch error
  and queued-success response bytes retain v4.9 English defaults; BM1 item
  defaults and explicit Chinese selection work; the fresh console returns
  Chinese. Before the correction, nine language assertions fail. Restoring only
  the original v4.9 function with a Go overlay also passes the same no-language
  single/batch byte comparisons. These requests only queue two synthetic rows
  and never start SMTP. The explicit preference precedence is unchanged.
- Chinese catalogue has no missing English key and preserves placeholders.
  [Catalogue scope](UI-CN-CATALOG.md). Independent code review has no remaining
  high/medium finding; identified editor helper/prototype and generic close
  label issues were corrected before final builds.
- Actual browser testing found the shared modal close button had a zero-size
  icon. Its explicit hit area/inline SVG was then independently reviewed and
  rebuilt; the matching U1 console component measured about 28px square and an
  actual click removed the dialog. The two source components are byte-identical.

## Browser evidence

Actual browser navigation covers overview, marketing, templates, Send API,
contacts, domains, mailboxes, SMTP, logs, settings and AI model settings.
Drag / AI / HTML choices remain visible; block and HTML editors open. The AI
fixture is explicitly disconnected. Save/send/upload/configuration writes are
refused by the fixture and are not claimed as verified functional operations.
English and Turkish selections change document language; restoring Chinese
restores the Chinese interface.

- [Desktop DOM measurements](../qa/ui-cn/final-desktop-pages.json): tested
  pages have viewport/document widths 1280/1280.
- [Real mobile DOM measurements](../qa/ui-cn/final-mobile-pages.json): all ten
  original pages have viewport/document widths 375/1100. These screenshots were
  captured in Chrome with a verified viewport, not an ineffective IAB override.
- [Screenshots and before comparison](UI-CN.md#visual-evidence).

## Baseline failures retained

`pnpm exec tsc --noEmit` fails on both the original and changed sources with
58 diagnostics and no added diagnostic. This is not reported as a passing
TypeScript check. `pnpm lint` also fails on both trees: the original script
scans generated bundles and vendored Monaco files in addition to source.
Changed application sources are checked independently. No lint rule is disabled
to conceal these baseline failures.

The 1100px minimum width is retained and explicitly fails a no-horizontal-scroll
mobile requirement; U0.1 owns that separate improvement. New outreach, MCP
two-client takeover and multilingual authoring requirements remain pending.

## Reproduction

Run frontend commands from `core/frontend` with Node 24 on PATH:

```sh
pnpm install --frozen-lockfile
pnpm build
node build-for-git.js
node --test qa/language-preference.test.mjs
python3 -m unittest discover -s qa/local-preview -p 'test_server.py' -v
pnpm exec rsbuild build --config qa/local-preview/rsbuild.config.ts
python3 qa/local-preview/server.py
```

The PostgreSQL tests require the same explicitly opt-in fixture variables as
BM0.1/BM1/BM4/BM2, plus `U0_TEST_POSTGRES=true`. They use isolated schemas and
never start the mail-stack entrypoint. Image validation is recorded below after the source commit so that its
provenance is unambiguous.


## Original image proof

Built clean source commit `4a2bc92c1e095ad4b94ed49353add5104a1dfdd5` for
Linux ARM64 using the unchanged `Dockerfiles/core/Dockerfile`. The resulting
image was only created for file extraction; its mail entrypoint was never run.

- Image: `sha256:c7dd3aa82b0719d80a8aacf208c59b32aae3b5761829c029f8adb797aefde0cf`.
- Built and image-extracted binary SHA-256 both:
  `95ee82a3d3553ff0496cf2ec99012434b6864c487cbcd06ea13e65e946a64d76`.
- The extraction container and temporary build stage were removed. Shared local
  test PostgreSQL is retained for the following U1 tests; unrelated containers
  are untouched. [Machine evidence](../qa/ui-cn/image-result.json).

The subsequent delivery commit only adds this validation record. Generated
vendor license/CSS bundles retain their build-output whitespace; application
source and documentation pass `git diff --check` when those assets are excluded.
