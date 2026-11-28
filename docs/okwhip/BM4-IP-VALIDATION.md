# BM4 IP lookup regression

2026-11-28. Local synthetic validation with Go 1.26.0.
Production change is limited to `CheckClientIP`: return the first lookup error
before evaluating the whitelist size. The existing second lookup error return
and the caller's `1002` handling remain unchanged. This refusal applies with
BM4 enabled or disabled. Empty lists and exact IP matches remain permitted.

## Before and after

Before changing the function, the new lookup regression ran against the existing
source. Eight cases passed; the first-query-error case failed in each of the
two BM4 flag states because the function returned no error. This was a semantic
test failure, not a compiler or environment failure.

```text
go test ./internal/controller/batch_mail -run '^TestBM4IPLookupContract$' -count=1 -v
exit 1 (expected before the patch)
rbac=""/first-error: database failure did not refuse the IP lookup: <nil>
rbac="true"/first-error: database failure did not refuse the IP lookup: <nil>
```

After the patch:

```text
BM4_TEST_POSTGRES=true go test ./internal/controller/batch_mail -run '^TestBM4IP' -count=1 -v
PASS
ok billionmail-core/internal/controller/batch_mail 0.906s
```

The lookup contract covers empty list, exact match, IP mismatch, first-query
error and second-query error with the BM4 flag empty/default-off and `true`. A GoFrame
driver supplies the Count results through an inert SQL link; it cannot open a
database socket or execute SQL. Subprocesses isolate the default ORM cache.

## Real HTTP and PostgreSQL

The opt-in fixture starts only GoFrame HTTP on loopback, with the real single,
legacy batch and BM1 `send_many` controllers plus their response middleware.
It uses the parent's official PostgreSQL 17.4 fixture at loopback and removes
its uniquely named schema. It does not start JWT/RBAC middleware: those policy
tests are a separate part of BM4, rather than a claim made by this IP fixture.

For each BM1/BM4 flag combination it distinguishes three failures:

- A nonempty whitelist with a different IP produces the existing IP refusal.
- A missing fixture whitelist relation causes the first Count to fail.
- A deliberately incompatible fixture IP-column type allows the total Count
  and causes the IP-filtered second Count to fail in PostgreSQL.

There are 36 actual HTTP requests: 24 single/legacy batch refusals, six enabled
`send_many` responses with both items refused, and six disabled `send_many`
requests retaining HTTP 404. Refused sends use code `1002`; mismatch and the two
database errors have distinct messages. After every request, actual PostgreSQL
counts confirm zero queue rows, zero contacts and zero contact groups.

Only the inner subprocess fixture entrypoints skip in the outer runner. The
parent lookup cases and the PostgreSQL/HTTP fixture execute and pass; an unset
`BM4_TEST_POSTGRES` skips the PostgreSQL fixture explicitly.

Raw local receipts: `artifacts/bm4-validation/ip/before-unit.log` and
`after-targeted.log` in the parent N2O workspace. No production database,
recipients, credentials, SMTP process or mail worker was used. The parent owns
the shared disposable PostgreSQL container and its eventual cleanup. Full BM4
build/vet/suite/image validation remains the parent integration gate.
