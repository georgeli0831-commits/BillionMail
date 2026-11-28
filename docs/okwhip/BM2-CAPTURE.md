# BM2 application capture hooks

BM2 captures events only when `BILLIONMAIL_OKWHIP_BM2_ENABLED=true` (literal,
case-sensitive). Disabled calls use the original queue/contact/stat paths and
never need a BM2 table. New capture helpers return errors to their transaction
owners; a capture error cannot report a successful queue/contact mutation.

## Delivery observations

`core/internal/service/maillog_stat/maillog_stat.go` adds one hook to
`AnalysisAndSaveToDatabase` / `saveAnalysis`. It collects every parsed
`MailSendRecord` with literal `sent`, `deferred` or `bounced`, before upstream's
one-row-per-queue collapse, and collects every `MailMessageID` mapping. The
source store commits these facts before the old `last_maillog_time_millis`
watermark is advanced. Capture failure returns before either watermark or
latest-stat writes. Existing parser/stat behavior then continues.

The source dedupe key is queue ID + status + DSN status. Repeated observations
preserve the first durable tuple; this is queue-state semantics, not an event
for every SMTP line. Mapping facts can arrive in a later batch. Recipient
comparison for API ownership remains exact; non-unique/ambiguous message IDs do
not justify guessing an owner. An exact-recipient mismatch remains unresolved
for the bounded 24-hour association window and never falls back to case-folded
localparts or the latest email. SMTP queue IDs are separate from RFC Message-IDs.

Raw logs rotate and the parser reads the current log. Completeness applies to
facts successfully captured from activation forward, with every participating
API/parser/webhook replica enabled consistently. It cannot recover arbitrary
rotated/offline history or intermediate states overwritten before activation.

## Queue references and API-template deletion

- Legacy single queue: `batch_mail_v1_api_mail_send.go:recordApiMailLog` routes
  enabled insertion through `webhook.QueueAPILogs`.
- Legacy batch queue: `batch_mail_v1_api_mail_batch_send.go:ApiMailBatchSend`
  routes each existing chunk through the same helper.
- BM1 queue: `okwhip/postgres.go:postgresTransaction.Insert` snapshots in its
  existing transaction. `QueueMessage.GroupID` / `okwhip_queue.go` carry the
  requested association, and the enabled hook reads the actual current template
  group under a shared row lock. BM1's idempotency and response identifiers stay
  in the same transaction.
- Delete: `batch_mail_v1_api_templates_delete.go:ApiTemplatesDelete` calls
  `SnapshotAPIDeletionTx` before deleting logs/templates. The deletion snapshots
  existing logs and takes the template's update lock, serializing it with
  enabled queue insertion. Enabled startup also reconciles existing API logs.

`capture_queue.go` snapshots log ID, RFC Message-ID, exact recipient, nullable
external ID, API endpoint template ID (`api_templates.id`) and actual group.
Explicit groups use `api_templates.group_id`; upstream-generated groups use the
existing deterministic `api_group_<api_templates.id>` relation. Queue insertion
and reference insertion commit together. References survive later log/template
deletion. Legacy insertion never selects BM1's optional `external_id` column;
reconciliation/deletion detect whether that column exists before querying it.
No email body, contact attributes, API key or SMTP credential enters a reference.

## Contact/group opt-outs

`capture_contacts.go:CaptureContactMutationTx` locks the exact target contacts
in ID order and invokes `CaptureUnsubscribeTx` before mutation, within the
caller's transaction. Only actual old nonzero → zero changes capture a source.
Repeated zero → zero writes do not emit; zero → one → zero increments the
persisted transition generation and emits again. A source snapshots the current
contact group and every explicitly linked API template; deterministic upstream
API groups are included. Groups with no API association emit nothing.

Exact upstream mutation hooks:

| Writer | Hook |
| --- | --- |
| Public `Unsubscribe` | Shared capture helper before each group update, within its existing unsubscribe transaction |
| Public `UnsubscribeNew` | Shared capture helper before the group update, within its existing transaction |
| Admin `EditContactsNDP` | Shared capture helper before the active update; enabled update explicitly uses the supplied transaction |
| Admin `EditContacts` | Enabled `ReplaceContactGroupsTx` retains existing relation IDs for retained groups and captures their actual transitions; removed relations are removed and new relations are created |
| CSV/TXT overwrite | `contact.BatchCreateContactsWithOverwrite` locks existing contacts before updating, and captures before every existing active-field update |
| Subscription attribute/status update | `subscribe_list.addOrUpdateContact` captures any active-field change in its full existing-row update within an enabled transaction |

`subscribe_list.updateContactStatus` is the public confirmation/resubscription
writer (`active=1`). It does not emit an opt-out. Transition generations increase
on the subsequent actual opt-out, so it needs no BM2 write of its own. New-contact
inserts, ignore-duplicate imports, group merges that only insert missing rows,
relation moves that only delete/create rows, contact deletion, and activity-only
writes do not change an existing active field to zero and do not emit opt-outs.
There is no database trigger and no claim to capture arbitrary external SQL.

Each captured transition creates one group-level source per linked API template;
dedupe includes API template + group + contact + transition generation. The
recipient is canonicalized for opt-out suppression. These sources carry no
log/message/external IDs and never select a historical email as their owner.

## Synthetic verification

No SMTP stack, parser daemon or real callback is used. PostgreSQL schemas are
unique per fixture and removed afterward. The application fixture runs in a
subprocess to isolate GoFrame's cached default database.

```sh
BM2_TEST_POSTGRES=true go test ./internal/service/maillog_stat ./internal/controller/batch_mail ./internal/service/okwhip -run '^TestBM2' -count=1 -v
```

Coverage includes two states before collapse, failure before watermark advance,
replay and late mapping, both public unsubscribe writers, admin editors, overwrite
imports, resubscription generations, no-template/multiple-template/autogenerated
associations, contact rollback, legacy snapshots without BM1's column,
reference survival after deletion, BM1 queue/ref/idempotency rollback, capture
failure rollback, and disabled paths with unavailable BM2 tables. Default-off
API compatibility is additionally covered by the existing BM0.1/BM1 tests.
