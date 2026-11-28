# U1: skip invalid addresses in an existing group

This narrow follow-up applies only to creating a campaign from existing
group/tag-selected contacts with U1 enabled. One unsupported address previously
caused the whole request to fail before any valid contacts could be queued.

The group-selection filter now skips an address when either U1 normalization or
the original email validator rejects it. It preserves valid recipient bytes,
existing contact records and the original abnormal-recipient exclusion. Global
suppression checks still run inside the existing task/recipient transaction.
No skipped address is queued or added to the suppression policy.

Successful U1-enabled responses include `data.skipped_count`, including zero.
It counts only invalid addresses after group/tag selection; abnormal recipients
and suppressed addresses are not included. A positive count is also shown in
the localized success message, which the existing console already displays.
For example, a group with one valid address and four invalid addresses returns
one queued recipient and `skipped_count: 4`.

An entirely invalid selection still returns `1003` and rolls back the task.
Policy lookup faults remain `1005` with full rollback, rather than being counted
or skipped. Other SQL errors retain their existing response mapping. This
change does not promise a new universal database-error code.

When U1 is disabled, the response retains its original `data.id` and success
message; `skipped_count` is omitted. Explicit API single/batch/send-many inputs
and test-send validation keep their existing refusal behavior. Shared
normalization, suppression and dispatch error classification are unchanged.
The new all-invalid message has a U1-only language key. The original off-path
message/key stays unchanged: explicit English and Chinese requests retain the
original English fallback, `500` error code and `data: null`.

## Focused verification

The new isolated PostgreSQL/HTTP fixture covers mixed valid/invalid groups,
original bytes, zero and positive counts, existing contacts, abnormal versus
suppressed exclusions, all-invalid rollback, selected tags, policy lookup
failure, real loaded language packs and U1-off response compatibility, including
explicit English/Chinese all-invalid errors with exact message and data values.
Before the production fix, five of its seven cases failed; after the fix all
seven pass. The existing submission suite also passes, including explicit API
invalid-input refusal and zero-write assertions.

An additional compatibility regression reproduced the shared-language-key
problem: explicit English passed while explicit Chinese failed before the key
was separated. Both pass after the correction.

The focused command below passes with `-race` (three parent entry tests,
6.040s); its template fixture also retains invalid test-recipient refusal.
`go build ./...`, `go vet ./internal/service/batch_mail
./internal/controller/batch_mail ./api/batch_mail/v1` and `git diff --check`
exit zero. Independent final review also passed all three entries with race
detection (6.058s), including eight group scenarios and real en/zh errors.

After alignment with merged U2 main `aded0855`, full seven-fixture Go regression
passes: **317 pass events including subtests / 20 packages / zero failures**;
build and vet pass. Eleven outer subprocess entry fixtures intentionally skip
because their parent tests execute the isolated cases; the separate manual
browser fixture also skips in this automated run. The new group's eight cases
run inside its subprocess, not as eight extra JSON pass events.
[Machine summary](../qa/u1-invalid-group/go-checks-summary.json).

The original frontend builds successfully (248 output files). Rebuilding does
not produce byte-identical assets: 246 files are identical, while the entry
runtime changes its build hash and the insertion order of the same 36 CSS chunk
IDs; the HTML changes its entry filename reference. Normalizing only those
runtime values yields identical entry content and HTML. The inherited validated
production assets are retained unchanged. An earlier draft prematurely claimed
full identity; this corrected result is the delivery evidence.
[Frontend result](../qa/u1-invalid-group/frontend-result.json).

No frontend source, dependency, module or authoring mode changes. The existing
generic success toast displays the returned count message. Image verification
is recorded for the final frozen source; no mail entrypoint is started.

Frozen source `2c8ba2c99e8a0c173c6adad10e1af4d78a16c0e1` was clean when built
with the unchanged original Dockerfile. ARM64 image:
`sha256:fd73675c5c42941023cb5cbfee8c5e06b448d330572c7677d6746718bf31ee62`.
Built and image-extracted binary SHA-256 both equal
`4f9759f32ce98d1e1604c26dd75554471505362d2a37a471c1791ff8a997d64d`.
The extraction container and temporary stage were removed. The documentation-only
delivery receipt is [image-result.json](../qa/u1-invalid-group/image-result.json).

Run from `core`, through the shared fixture lease:

```sh
U1_TEST_POSTGRES=true BM1_TEST_POSTGRES=true \
python3 /path/to/artifacts/u2-validation/run-fixture.py \
go test -p 1 ./internal/controller/batch_mail \
  -run '^TestU1(InvalidGroupPostgres|SubmissionPostgres|TemplatePostgres)$' \
  -count=1 -race -v
```

Fixtures use disposable schemas and `.invalid` addresses. They start no mail
transport. This document is not evidence of deployment or a production send.
