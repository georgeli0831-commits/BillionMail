# U3a delivery validation — 2026-11-30

Production source commit: `2cdacf4f0b6db480dd0adc1b0fefaaa079bb109a`, based on fork main `f0a75c3c`. This delivery adds documentation/receipts only. Parallel U3b search and U5 AI sources were excluded from the source archive, frontend routes and image.

## Checked results

| Check | Result | Evidence |
| --- | --- | --- |
| Go production build / vet | exit 0 / 0 | `docs/qa/u3a/go-checks-summary.json` |
| Nine opt-in PostgreSQL groups + engineering MCP SDK | 396 pass events, 27 passing packages, 0 failures | same receipt; 17 skips are internal fixture/manual entry points |
| Frontend regression | 44/44, including 20 new sourcing cases | root `artifacts/u3-validation/frontend-tests.log`; counts checked during delivery |
| MCP transport regression | 16/16 | re-run in the isolated release worktree with Node 24, `npm test` |
| Normal frontend build / copy | 266 files, identical paths and SHA256 | `docs/qa/u3a/frontend-production-manifest.json`; every public file checked again during delivery |
| Changed frontend ESLint | exit 0 | root validation; no additional source changes in this delivery |
| TypeScript | 7 inherited TSX diagnostics, no new diagnostics | independent comparison against the UM baseline; this is not a zero-error claim |
| Source-only whitespace check | exit 0 | excludes generated `core/public/dist` |

Compiler-generated Naive UI CSS strings contain trailing whitespace in the generated JavaScript. They remain byte-identical to the normal build; no generated string was hand-edited to hide those warnings.

The independent code review passed Stage 1/2 code checks after eight medium findings were repaired: route reuse, duplicate counterpart identity, MCP argument limits, response size, strategy pagination, native Excel dates, unsafe type casts and outdated permission descriptions. That code review is separate from the unfinished browser acceptance below.

## Original Dockerfile image

The build used a clean `git archive` of the source commit, not the dirty parallel-development worktree. `Dockerfiles/core/Dockerfile` is unchanged from the baseline. The local image was built for `linux/arm64` and was **not started**.

- Image: `billionmail-core:okwhip-u3a-local-20261130`
- Image ID: `sha256:7fbcbcd0d742e8f2c880815b56fbb9083ad7f14671d404d4680671feec267351`
- Built binary SHA256: `b0e2bfa75f1191d2948e7900679d2c4aae492d75af8bfc2c2f0a0228584e4f57`
- Binary extracted from image: the same SHA256.

The image ID was read back from Docker during delivery. Receipts: `docs/qa/u3a/image-result.json` and `source-archive.json`. No SMTP/mail entrypoint was run, no real message was sent, and this is not a production deployment.

## Acceptance still open

The original browser UI completed synthetic login and saved a strategy, original contact group, keyword and country filter through real Go/JWT/isolated PostgreSQL. Database readback was one strategy and zero companies, original contacts or prospects.

Both automated browser file-chooser attempts timed out and reset the browser tool. **Browser file selection → import → owner approval has not passed as a complete flow.** Parser tests cover real BIFF8/corrupt XLS, native XLS/XLSX dates, 1904 epoch, invalid 1900 leap day, bounds and Worker termination. Go/PG tests cover import, approval, suppression, idempotency, version conflicts and audit rollback. Those tests do not replace the open browser acceptance. The temporary fixture was cleaned up.

Engineering SDK HTTP/stdio calls passed, but actual Codex and Claude desktop clients remain **待验**. `BILLIONMAIL_OKWHIP_MCP_ENABLED` and U3 remain off by default; old tokens gain no new scopes.

The original frontend has inherited dependency audit debt: critical 1 / high 28 / moderate 31 / low 4, including `form-data@4.0.2`. U3 uses JSON rows and a local Worker; no new reachable path was confirmed. The pinned new SheetJS version had no new `xlsx` audit entry. Do not report the whole frontend as vulnerability-free.

## Release boundary

The owner authorised completed work to be reviewed, merged and released by Claude. This PR is ready for code review with the above acceptance limitations explicit. Merge is not deployment: a usable production host and HTTPS console have not yet been verified. The website single-entry PR #118 must wait for the real console URL. New VPS/data purchases and real sending remain separate owner decisions.

See [feature and preservation details](U3-CUSTOMS.md) for the exact new/optimised modules and original UI retained.
