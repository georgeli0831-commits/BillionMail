# UM / original-console navigation merge validation

This merges `okwhip/main` at `72d5882de8d590c0408d16827bc2035350fa52de`
(the reviewed original-console return navigation) into UM PR12, previously
`9112b2f4696f85244102345593fee7a6cd2b53b7`. No Go production source changed.
Only generated frontend conflicts required resolution; the normal frontend was
rebuilt and recopied instead of hand-merging generated assets.

Fresh checks on 2026-11-29 (Asia/Singapore):

- `go build ./...` and `go vet ./...`: exit 0.
- All eight PG opt-ins (`BM01`, `BM1`, `BM4`, `BM2`, `U0`, `U1`, `U2`, `UM`)
  plus `UM_TEST_SDK=true`, `go test -p 1 -json ./... -count=1`: 360 passing
  test/subtest events, 23 passing packages, zero failures. The global PG fixture
  lease covered the entire run. Sixteen skip entries are the same internal
  fixture/manual entry points described in UM-VALIDATION.md, not failed tests.
- Node 24 frontend tests: 24/24; Python static-preview tests: 25/25;
  acceptance-bridge tests: 5/5; transport tests: 15/15. The first sandbox-only
  Python attempt could not bind ephemeral loopback ports; the same tests passed
  with that OS restriction lifted. No persistent preview service was started.
- Transport typecheck/build, changed-source ESLint, normal production build/copy
  and separate fixture build all exited 0. All 250 copied production files match
  the same normal build by path and SHA256. The trusted return target is
  `https://okwhipwholesale.com/admin/overview`; local HTTP is fixture-only.
- `tsc --noEmit` exits 2 with the same seven inherited TSX diagnostics, byte for
  byte equal to the prior baseline. Full Vue template typechecking is not claimed.

[Merge checks](../qa/um-merge/merge-summary.json),
[Go checks](../qa/um-merge/go-checks-summary.json),
[production manifest](../qa/um-merge/production-manifest.json),
[engineering SDK receipt](../qa/um-merge/sdk-real-go-pg.json).

MCP still requires literal `BILLIONMAIL_OKWHIP_MCP_ENABLED=true`; it is off by
default. HTTP/stdio SDK engineering verification is not actual Codex/Claude
client acceptance (`desktop_clients_verified=false`). Actual client verification
is required before enabling MCP in production. No real email was sent. No new
Docker image or public deployment is claimed for this merged frontend build;
the older image receipt belongs to its original source snapshot.
