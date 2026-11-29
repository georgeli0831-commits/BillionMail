# UM shared application services

The UI and MCP adapters call `service/okwhip/console`, with a trusted
`authz.Principal` produced from the UI login context or verified MCP token.
The service performs the same action authorization before business queries or
mutations. The agent transport does not call controllers or duplicate SQL.

## Statistics

The original task overview, API overview and task send-count controllers now
delegate to `console.Service`. Their aggregate queries and result construction
live once in that package and use the injected database/request context.
`TaskSendCountSummary` calls the same application operation and omits only
`minute_details`; it exposes no individual recipient rows.

Normal response compatibility is checked against actual HTTP bodies captured
from the original controllers at source tree `3aa00c0a`, before extraction.
`controller/batch_mail/testdata/um-stats-wire.json` contains 36 cases: Chinese
and English, BM4/U1 on/off combinations, populated/empty results and all three
routes. No real customer data or mail transport is used. The ordinary regression
compares the complete response body bytes, including field order, messages,
zero counts and null arrays. The capture mode is explicit and never part of
ordinary tests.
An independent Go overlay restoring all three original controller files also
passes the same 36 complete-body comparisons; the current shared controllers
pass without any whitespace trimming of the HTTP payload.

### Intentional query-error correction

Claude desktop message 139 approved this narrow, unconditional correction:
task overview previously ignored open/click query errors; API overview ignored
its per-API aggregate/open/click errors. Those five failures now propagate.
The UI uses the existing `success/code/msg` error path, and the MCP adapter
receives an error rather than fabricated zero statistics. Genuine zero counts
remain successful zero counts. No new frontend error branch is needed.

Real PG tests hide each queried relation in turn. The before run fails the
five formerly ignored cases; the corrected run exercises ten query boundaries
(including existing template/task/dispatch failure paths). UI failure format
is checked with BM4/U1 both on and off, except that U1-off intentionally does
not read the dispatch table. Each MCP application method returns an error.
SDK/HTTP transport error-code checks belong to integration validation.
All aggregate models carry the caller context. An actual exclusive table lock
test supplies a 150ms deadline, verifies bounded query cancellation, releases
the lock and confirms the next normal query succeeds.

## Suppression and atomic completion

The same application methods serve UI list/check/add/remove/import. Existing
UI owner guards remain, and the shared action policy rechecks active authority.
MCP has check/add only. Its source and actor label come from the verified
client as `agent:<client>`; caller-supplied source cannot override them.
Repeats preserve the active policy's original source, actor and time.

`suppression.Actor` adds two trusted Go-only fields. A zero `Label` retains the
original numeric administrator identity. `AfterTx` runs before COMMIT on both
fresh mutations and idempotent replays. The MCP add method requires that hook;
the transport supplies the durable call-completion audit operation. Audit or
COMMIT failure returns a zero result and rolls back policy, native audit and
completion rows together. This does not change the independent U2 public
transaction helper.

Real PG tests verify callback failure, successful replay completion, failed
replay without altering the prior result, and an actual deferred constraint
that rejects COMMIT after callback writes. Repairing the constraint permits a
normal retry. Shared-service tests also cover UI/MCP readback equality,
server-owned provenance, readonly statistics and owner-only action refusal.

The existing U1 count fixture now seeds a synthetic active administrator and
trusted request context for its real HTTP calls. It continues to assert the
same suppression counts and off-state response; it no longer bypasses the
new shared application authorization.

## Reproduce the focused checks

Acquire the shared PG fixture lease, use `-p 1`, and set both `UM_TEST_POSTGRES`
and `U1_TEST_POSTGRES` to literal `true`. Each fixture owns and cleans a schema.

```sh
go test -p 1 -race ./internal/controller/batch_mail \
  ./internal/controller/okwhip_suppression ./internal/service/okwhip/suppression \
  -run '^(TestUM.*|TestU1SuppressedCountPostgres|TestU1HTTPPermissionsCRUDAndNoJWTExemption|TestU1StoreMatchingAndAuditedCRUD|TestU1MutationAuditFailureRollsBackEveryWrite)$' \
  -count=1
```

Full regression, original-image build and actual desktop-client takeover are
separate integration checks. These service tests do not claim a deployment,
actual client connection, real email or WhatsApp access.
