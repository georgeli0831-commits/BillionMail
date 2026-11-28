# BM4 integrated validation — 2026-11-28

Tested implementation: `093d88ee71477dd3da23fe261e4148ecbfead8c4`.
Base: merged BM1 `81b17033de4997a564954c7e3db5ec1291d20138`.
Runtime: Go 1.26.0, darwin/arm64; official PostgreSQL 17.4-alpine on loopback.

## Final checks

```text
$ go build ./...
exit 0; no stdout/stderr
$ go vet ./...
exit 0; no stdout/stderr
$ BM1_TEST_POSTGRES=true BM01_TEST_POSTGRES=true BM4_TEST_POSTGRES=true go test ./... -count=1 -json
exit 0
99 test pass events including subtests; 8 tested packages passed; 0 failures
```

The five outer subprocess-only entrypoints intentionally skip without their
internal marker; their parent tests execute the real child fixtures. No requested
PostgreSQL fixture was skipped. Packages without test files are not counted as
passed test packages.

- Actual GoFrame route bindings match the catalog in four BM1/BM4 combinations,
  including multi-method request metadata. The moved controller inventory is
  independently checked against the original 18-controller baseline.
- Actual JWT/RBAC middleware executes the three original aggregate handlers.
  Every other protected route is refused for readonly before a sentinel can run.
  Unknown paths/methods are refused even with administrator context.
- The same tokens are retested after membership revocation, role/account
  disabling and database failures. Language-setting refusals and invalid API
  keys are checked with zero side effects. Disabled-mode cold/warm behavior and
  error-response bytes preserve the prior contract.
- Existing administrator IDs, names, hashes, tokens and memberships survive
  repeated migration. Missing administrator authority does not promote an
  ordinary account. A migration error prevents subsequent registered handlers;
  `InitDatabase` directly returns it to the existing startup caller.
- Fresh token generation and PostgreSQL persistence failures roll back the
  complete fresh seed. Retry succeeds; a real OptionsMgr reads the exact raw
  synthetic token, and existing-account calls do not regenerate credentials.
- The IP fixture exercises 36 real HTTP requests over all flag combinations;
  both lookup errors and mismatches remain distinct and create zero contacts,
  groups or queue rows. See [its before/after proof](BM4-IP-VALIDATION.md).

Independent Stage 1/2 review passed with no remaining findings. Its single final
focused rerun passed authz (2.811s), routes (1.167s) and database initialization
(1.166s); IP was independently rerun earlier. Optional translation-file fallback
messages appear in the synthetic fixture; translated UI is outside this check.

## Original image build and binary integrity

The original `Dockerfiles/core/Dockerfile` was unchanged. A temporary context
contained the newly built `core/billionmail-arm64`, the five upstream core asset
directories (`manifest`, `languages`, `public`, `resource`, `template`) and the
unchanged helper/configuration files named by that Dockerfile.

```sh
# From core:
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -buildvcs=false -o "$BM4_CONTEXT/core/billionmail-arm64" .
# From repository root:
docker build --platform linux/arm64 --build-arg TARGETARCH=arm64 -f Dockerfiles/core/Dockerfile -t billionmail-core:okwhip-bm4-local-20261128 "$BM4_CONTEXT"
```

- Image ID: `sha256:c6b96c9741209834110ec4404d1f4ecbb36879531efe812c40c9d75cf33afb45`.
- Built and extracted binary SHA-256 both:
  `7792f845cd3ae3fd88cdda35d2029c81600ff2ee5ef5fba835e1113eec48d87c`.
- A created-but-never-started inspection container supplied the extracted binary.
  The image entrypoint, supervisor, SMTP and mail workers were never run.

The inspection container, temporary image context and dedicated PostgreSQL
container/anonymous volume were removed and verified absent. Unrelated
containers were left untouched. Raw local logs and receipts remain in the parent
workspace `artifacts/bm4-validation/`; no databases or binaries enter Git.

## Scope

All addresses, keys, tokens and accounts used here are synthetic. This is local
source/integration validation, not production or deployed-role acceptance. BM4
remains disabled until explicitly configured; it adds no readonly frontend,
transport, account-management API or protection claim for root tracking/proxy
routes. No real email, live credentials or official-upstream push was used.
