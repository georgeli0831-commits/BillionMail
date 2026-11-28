# U1 dispatch and final SMTP policy

Local implementation and synthetic validation, 2026-11-29. No deployment, real
SMTP, customer data or paid service was used.

## Coverage

Protected Go paths use `EmailSender.SendWithContext`: API dispatch (active and
legacy workers), campaign dispatch, template test, subscription confirmation and
welcome, and the public campaign form's welcome confirmation. Submission guards
run before contact/queue writes. Dispatch re-checks queued items, and the sender
checks immediately before each SMTP envelope, including its reconnect retry.

`EmailSender.Send` retains its original exemption for the unsubscribe notice sent
to the same consumer and operational administrator alerts (quota/blacklist).
Mail injected directly into Postfix by Roundcube or an external SMTP client does
not pass through these Go guards and is outside U1. SMTP already in progress
cannot be recalled; the policy does not claim otherwise.

## States and failures

- `api_mail_logs.status = 4` means `SUPPRESSED`.
- `recipient_info.is_sent = 3` means `SUPPRESSED`.
- Both are written together with the terminal record in
  `okwhip_suppressed_dispatch` in one transaction. Existing upstream columns are
  SMALLINT without value CHECK constraints; no upstream table DDL is changed.
- The registry is immutable per `(kind, item_id)`. Removing the original policy
  entry does not replay a previously stopped item.
- Campaign completion always recognizes historical `is_sent = 3` terminal rows,
  including after U1 is disabled. This uses only the existing recipient-table
  completion query; it adds no disabled-path lookup of a U1 table. Existing data
  that never enabled U1 has no state 3 and retains the original behavior.
  Suppressions are excluded from SMTP success/failure/rate counters. The existing
  `total_sent` and per-minute send-count definitions stay unchanged.
- `/api/batch_mail/task/send_count` adds `data.suppressed_count` only while U1 is
  enabled, including an explicit zero. It counts terminal registry decisions for
  that task within the selected `created_at` time range; it is absent when off.
- `/api/batch_mail/task/list` separately returns `suppressed_count` while U1 is
  enabled. Pending and progress include terminal suppressions as processed work;
  sent, success and error counts retain their original SMTP meanings. A fully
  suppressed completed task has zero pending, 100% progress and zero sent. The
  field is absent and the original formulas apply when off.
- A `LookupError` stops sending and leaves API status pending. Campaign results
  drain, reset deferred fetched rows to pending, and rewind the running loop's
  cursor before retrying after one second. They never become `status = 3`,
  `is_sent = 1` or completed work because a policy lookup failed.
- Unstarted fetched campaign rows are restored on cancellation. Submitted work
  is drained before cleanup so an in-flight SMTP operation is not requeued.
- `RecipientError` is a permanent unsupported-address input error, separate from
  a retryable `LookupError`. API queues conditionally record failure `status=3`
  and its reason. Campaign invalid rows stay pending rather than fetched until
  their ordinary failed state `is_sent=1` is persisted; only an actual state
  transition increases failed/rate metrics. They never reach SMTP or the
  suppression registry. Database write failures remain retryable and do not
  requeue real SMTP outcomes. Duplicate terminal results do not add metrics.

The SMTP lookup has a three-second context. No suppression database transaction
spans SMTP I/O. The sender mutex serializes its existing SMTP connection, while
short policy transactions follow the shared suppression lock before row writes;
policy mutations do not acquire a sender mutex.

## Off compatibility

Only the literal `BILLIONMAIL_OKWHIP_U1_ENABLED=true` enables these guards. With
it off, protected sender calls immediately delegate to the original `Send`,
submission/dispatch policy helpers return before querying Postgres, campaign
scheduling follows the original implementation, and the count response has no new
field. The executor still recognizes existing state-3 terminal rows so a task
partially processed with U1 can finish after shutdown and restart with U1 off.
Suppression breakdowns remain hidden while off; list/count responses retain their
original fields and formulas, so those off summaries do not display historical
suppression progress. Re-enabling U1 restores its separate suppression breakdown.
Enabling U1 requires BM4; initialization owns that validation.

## Synthetic verification

Fixture: existing loopback PostgreSQL at `127.0.0.1:25439`, database/user
`bm1_fixture`; each package creates and drops only its own unique schema. The
shared fixture/server/volume is retained. SMTP and HTTP test servers bind only
loopback and use `.invalid` synthetic addresses.

Focused command (from `core/`; a writable Go build cache may be supplied):

```sh
U1_TEST_POSTGRES=true go test \
  ./internal/service/mail_service ./internal/service/batch_mail \
  ./internal/controller/batch_mail ./internal/controller/subscribe_list \
  ./internal/controller/campaign \
  -run '^TestU1(SMTP|Dispatch|Template|SuppressedCount|Subscription|PublicCampaign)' \
  -count=1 -v
```

Observed focused checks:

- SMTP: blocked and lookup-error recipients produce zero SMTP envelopes; allowed
  mail is delivered once; a suppression added after the first transient SMTP
  failure blocks the reconnect retry; exempt notices and off/missing-table calls
  retain their behavior.
- API: both send implementations and queue workers stop queued-before-ban work
  as terminal 4; lookup errors leave pending state; allowed work reaches only
  the synthetic SMTP server; terminal items stay stopped after policy removal.
- Campaign: queued-before-ban work becomes terminal 3 without SMTP metrics;
  completion recognizes it; the same running processing loop recovers after a
  missing policy table is restored and sends the reset lower-ID recipient once;
  cancellation resets fetched but unstarted work. An additional restart case
  persists one suppression, cancels before the remaining recipient starts,
  disables U1, makes its tables unavailable, and resumes through `ProcessTask`:
  the task completes with one synthetic SMTP send and one separately retained
  suppression, never two sends.
- Actual GoFrame HTTP + Postgres template-test and send-count responses, including
  a separate suppression count, fully suppressed completed task-list progress,
  and identical off response without the registry.
- Subscription submit/confirm controllers, transactional contact mutations and
  confirmation/welcome wrappers refuse blocked addresses and lookup failures.
- Actual public-form controller over HTTP with a synthetic session refuses both
  policy hits and lookup failures with zero contact rows; its welcome wrapper is
  protected before sender setup.

These focused checks do not claim full authentication middleware acceptance or
Postfix-level policy enforcement. Root integration owns the complete build, vet,
front-end and image validation.

## Upstream files touched

- `core/internal/service/mail_service/sending.go`: retain the original exempt
  sender and add a shared opt-in policy hook before each SMTP attempt.
- `core/internal/service/batch_mail/api_mail_send.go`: active and legacy API
  dispatch guards and retryable policy-error handling.
- `core/internal/service/batch_mail/task_executor.go`: campaign dispatch/results,
  retry cursor recovery, cancellation cleanup routing, and completion recognizing
  historical terminal state 3 even when U1 is later disabled; completion reads
  only the existing recipient table and does not count state 3 as SMTP success.
- `core/internal/controller/batch_mail/batch_mail_v1_send_test_email.go`: protect
  template-test recipients before setup and at final SMTP dispatch.
- `core/internal/controller/subscribe_list/subscribe_list.go` and the submit/
  confirm controllers: protected confirmation/welcome wrappers and atomic guards
  before contact mutations, retaining unsubscribe-confirmation exemption.
- `core/internal/controller/campaign/campaign_v1_form.go`: public subscription
  contact transaction and welcome confirmation guard.
- `core/api/batch_mail/v1/batch_mail.go` and the task list/send-count controllers:
  optional separate suppression counts and enabled-mode processed progress;
  disabled-mode response fields and statistics formulas stay unchanged.
