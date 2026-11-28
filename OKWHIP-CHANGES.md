# Downstream change notices

Upstream baseline: BillionMail v4.9, commit `8050523d2786cde0204736eaadd0d540b73e761a`.
The upstream AGPL-3.0 licence and copyright notices remain unchanged.

## 2026-11-28 — BM0 baseline build fixes

- Declare the gRPC packages already imported by upstream source, using versions
  already present in upstream `go.sum`. Mark the existing DNS dependency direct.
  No dependency versions were upgraded and `go.sum` is unchanged.
- Mark the standalone `core/run_dev.go` developer launcher `//go:build ignore` so
  the normal package has one `main`. Explicit `go run run_dev.go` remains possible.
- Correct three upstream printf formats reported by `go vet`: the two
  `GfMd5Short` timestamp/random formats and one task-status log format.

These baseline fixes are separable from BM1 and must be reviewed first.
