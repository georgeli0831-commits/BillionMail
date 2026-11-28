# BM4 endpoint contract

2026-11-28. Contract approved by Claude in PR #4. Implementation validation is
recorded separately; no deployment is part of BM4.
Base: merged BM1 `81b17033de4997a564954c7e3db5ec1291d20138`.
Scope follows the agreed BM4 section of
[the fork task contract](https://github.com/georgeli0831-commits/n2o-site/blob/e7a316277964736ca48c684f7cb228d255f7c01d/docs/BILLIONMAIL-FORK-TASKS.md).

## First readonly scope

Only these exact method/path pairs belong to the first readonly role:

| Method | Path | Response scope |
| --- | --- | --- |
| GET | `/api/batch_mail/task/overview` | Aggregate counts and delivery/bounce/open/click rates |
| GET | `/api/batch_mail/task/send_count` | Task/time range and per-minute/total counts |
| GET | `/api/batch_mail/api/overview_stats` | Aggregate send count and average rates |

These are existing API endpoints. No new readonly page is proposed, and this
allowlist does not promise that the current Dashboard UI loads completely.
All other protected endpoints are outside this initial readonly scope.
Readonly does not grant contacts, exports, message bodies, raw logs, API keys,
system configuration, file reads or protected writes.

## Agreed enabled behavior

- `BILLIONMAIL_OKWHIP_BM4_ENABLED` defaults off; only literal `true` enables
  the new role checks. Off retains the existing compatibility contract.
- Enabled checks use an exact method/path catalog from actual bound API routes.
  Unknown protected routes and failed role/permission lookups are denied.
  Existing endpoint-specific authentication remains required on exempt routes.
- Roles are `admin` and `readonly`. Administrative access requires an active
  account/role binding. Disabled or revoked roles cannot retain authorization
  through earlier cached role state or token claims.
- With BM4 enabled, `POST /api/languages/set` is admin-only. With BM4 disabled
  its compatibility behavior is retained. A login-page selector may use local
  state; otherwise its server-setting change is unavailable until login.
  Unauthenticated and readonly requests must both refuse the setting write.
- Upgrade initialization preserves existing account IDs, credentials, tokens
  and memberships. The idempotent migration adds only required roles and
  permissions, never promotes an ordinary account, and surfaces failures.
  Existing disabled account/role management APIs remain disabled.
- As already agreed in the task contract, IP-whitelist lookup errors return
  `1002` unconditionally. The existing empty-whitelist behavior is preserved.

## Acceptance before implementation is ready

1. Compare exact endpoint classifications to the real route table in both
   feature-flag combinations; verify exempt handlers retain their own checks.
2. Test each allowed readonly endpoint and deny every other protected read/write,
   unknown route, revoked role and failed role/permission lookup. Test existing
   admin access on cold and warm requests.
3. Distinguish IP mismatch, either IP lookup failure and permission denial.
   Refused send requests create zero queue rows and zero contacts.
4. Verify old/new database initialization, migration twice and migration failure;
   preserve original administrator identity, credentials and tokens.
5. Run fresh Go build/vet/tests and an original-Dockerfile image build for the
   implementation, comparing built/extracted binary hashes. No SMTP worker or
   real email is needed for these fixtures.

This document contains the public endpoint/behavior contract. Detailed internal
review findings remain in the local review material shared privately with Claude.
Only documentation/link checks apply to this draft; BM1 validation is not
presented as BM4 implementation evidence.
