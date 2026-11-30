# B2 application boundary

Local implementation only. This document does not approve deployment, claim a
host firewall is installed, or establish that running Postfix/Roundcube queues
have been tested. The separate console network boundary and full-stack fixtures
remain required by `PRELAUNCH-SAFETY-PLAN.md` and `DEPLOYMENT-RUNBOOK.md`.

## Default and operator semantics

`outboundpolicy.Require()` returns a typed `DisabledError` unless the process
environment contains exactly `BILLIONMAIL_MAIL_DELIVERY_ENABLED=true`. Missing,
malformed, whitespace, uppercase and alternate truth values stay blocked. There
is no UI/API/database enable control, nor fallback to the editable `.env` file.
The explicit environment value is for a separately approved delivery process or
isolated legacy regression tests; setting it is not production authorization and
does not remove the console profile's kernel egress restrictions.

The typed error means **unaccepted/unattempted**, not sent, failed SMTP delivery
or recipient suppression. APIs return an explicit unsuccessful response with
code 503 before queuing/contact mutations or credential lookup. Original editor,
template, company/import, draft, and unsubscribe acceptance routes are retained.

## Implemented application gates

- Original API single/batch, BM1 batching, template test, campaign create/resume,
  direct task creation services, API worker/queue and campaign dispatcher entry
  points check before work is accepted or storage is accessed.
- Queued API/campaign send guards recognize the typed refusal. Pending records
  are not converted to SMTP failure/success or suppression; fetched unattempted
  campaign records are returned to pending without incrementing send/failure
  counters. Send results already accepted by SMTP retain their normal handling.
- Postfix queue flush (all/domain/ID) is refused before Docker calls, including
  a second check inside the deferred domain-flush callback.
- New subscription submissions and campaign form POSTs are refused before
  contact changes or asynchronous confirmation scheduling. Existing subscription
  confirmations still accept their tokens, but do not schedule welcome mail in
  console mode. Public unsubscribe processing is unchanged; its optional notice
  is not scheduled while blocked. Direct confirmation/notice helpers also stop
  before template/contact or mailbox credential reads.
- Quota alerts stop before their sent-cache bookkeeping; blacklist alerts stop
  before reading SMTP credential settings. Blacklist alert setup, which
  originally automatically tested SMTP and sent mail, is explicitly refused in
  console mode rather than silently saving or reporting a successful test.
- `timers.Start` registers none of the original mail dispatch, AUTH-probe,
  mailbox/DKIM/DNS maintenance, renewal, queue-stat or mail-container jobs in
  console mode. Customer sourcing/model/MCP workers are initialized separately
  by their existing feature controls; this change does not enable them.

The central sender also gates local password lookup, connected clients, each
envelope/retry, and each AUTH callback. A disabled connection closes locally
without QUIT/RSET or AUTH cleanup commands. Relay tests and periodic probes stop
before credential use/cache access; the original relay list does not decrypt its
stored password or reuse a cached green status while blocked. SMTP testing is
explicitly unavailable rather than represented as a successful check.

Once DATA starts, interruption remains an ordinary uncertain SMTP outcome, never
a typed unattempted/pending refusal. Checks after 354, before writing the body
and before its terminator prevent further submission while blocked. A successful
final 250 remains successful even if the flag changes while awaiting that reply.
Deterministic in-memory SMTP tests cover these transitions, existing connections,
LOGIN username/password boundaries and no cleanup commands/reconnect after block.

## Startup without Docker/mail daemons

The public `dockerapi.NewDockerAPI()` factory selects `NewConsoleAPI()` before
reading environment options whenever delivery is blocked. Its custom
RoundTripper always returns a synthetic unavailable response; it never reads
DOCKER_HOST, opens a socket, resolves a hostname or contacts the daemon. Existing
controllers receive a valid client object and explicit unavailable errors rather
than nil-pointer panics. Container discovery and Rspamd initialization are skipped.
Roundcube and Rspamd proxy routes remain registered but return a clear 503 while
their mail services are intentionally absent. The original delivery path remains
available only with the explicit process opt-in and independent delivery review.

## Focused tests and remaining evidence

Unit tests cover strict flag parsing/wrapped errors, default refusal before
request/storage access, direct dispatch and task state, BM1, queue flush,
subscription/confirmation and operational alerts, no-daemon startup, and local
Docker read/mutation rejection without consulting its environment socket.

`TestB2PendingWorkUnchangedPostgres` uses the project's existing disposable PG
fixture and must run through its shared lease with `-p 1` and
`U1_TEST_POSTGRES=true`. It seeds pending API/campaign/recipient records, invokes
blocked dispatchers, and verifies all statuses remain pending. A skipped fixture
test is not PostgreSQL acceptance.

Local verification: the B2 worker's 13-package focused suite passed with one
PostgreSQL fixture skipped, and `go vet` for the same packages passed. The root
agent separately ran `U1_TEST_POSTGRES=true go test -p 1 -count=1
-run '^TestB2PendingWorkUnchangedPostgres$' ./internal/service/batch_mail` through
the shared fixture lease: `ok` (0.417s), without a skip. This records the root
agent's execution result, not a second PostgreSQL run by the B2 worker.

Legacy delivery-specific regressions run only with the explicit process opt-in
in their isolated synthetic fixture. B2 tests override it to false. Neither unit
tests nor this process flag prove IPv4/IPv6/host-gateway isolation, running
Postfix transport/queue protection, credential privacy or actual provider access.


Final combined-source acceptance:738 Go test pass events across44 tested packages, build/vet passed,17 special UI/capture fixtures explicitly skipped; the live disposable PG pending-work and relay-index cases ran without skip. Original frontend184 tests pass. See[B2 validation](B2-VALIDATION.md) for exact source/image identity and the separate actual console/network receipts. No production or running-mail-stack acceptance is implied.
