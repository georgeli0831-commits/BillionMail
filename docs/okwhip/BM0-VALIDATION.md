# BM0 baseline build repair — 2026-11-28

Base: BillionMail v4.9, `8050523d2786cde0204736eaadd0d540b73e761a`.
These changes contain no send API extension, runtime setting, schema, UI or
mail-transport change.

Observed failures before the repairs:

1. Default `go build ./...` reported that `go.mod` needed updates. Existing
   upstream `files_v1_download_file.go` imports gRPC codes/status. The selected
   versions were already present in upstream `go.sum`.
2. After resolving that declaration with a temporary modfile, the normal build
   failed because both `core/main.go` and developer launcher `core/run_dev.go`
   declare `main` in the root package.
3. `go vet ./...` identified two `GfMd5Short` format strings with three verbs
   for two integer arguments and a log formatting an integer status with `%s`.

Narrow repairs:

- Declare gRPC 1.71.0, its existing genproto/protobuf requirements and mark the
  already-used DNS module direct; no version upgrade or `go.sum` change.
- Add `//go:build ignore` to the standalone developer launcher. Explicit
  `go run run_dev.go` still selects that file.
- Use `%d_%d` for the two timestamp/random strings and `%d` for the status log.

Verification uses the default `go build ./...` and `go vet ./...` from `core/`,
with Go 1.26.0 and task-only Go caches. A clean detached worktree of the BM0
commit is checked separately before the BM1 feature commit, so that API feature
code cannot mask baseline build errors. Actual results are retained in the
parent handoff and local validation output; no binary or dependency cache is
included in this patch.
