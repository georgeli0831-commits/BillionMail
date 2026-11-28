# BM4 role enforcement and initialization

BM4 adds opt-in role enforcement to the existing registered `/api` group.
It does not add a readonly frontend or deploy a server.

## Configuration and compatibility

`BILLIONMAIL_OKWHIP_BM4_ENABLED=true` enables the role checks. Other values leave
RBAC disabled and keep the legacy JWT path-exemption behavior. BM1 remains an
independent flag; its disabled endpoint remains absent. The IP-whitelist
lookup-error rule is unconditional: either query error is returned as `1002`,
while an empty list keeps the established allow behavior.

With BM4 enabled, JWT and RBAC use the same exact public method/path catalog.
Public subscription/unsubscribe handlers and API-key send handlers retain their
own validation. The protected catalog comes from the request metadata of the
same controller objects used in production bindings. Multi-method metadata is
expanded the same way as GoFrame. Unknown protected routes are denied before
administrator shortcuts.

## Roles

- `admin`: all cataloged protected API endpoints.
- `readonly`: only the three database aggregate reads below, with active
  role/permission bindings. No contact records, exports, message content, raw
  logs, system configuration, file access or protected writes are granted.

| Method | Path |
| --- | --- |
| GET | `/api/batch_mail/task/overview` |
| GET | `/api/batch_mail/task/send_count` |
| GET | `/api/batch_mail/api/overview_stats` |

A valid token alone is insufficient: enabled requests re-read the active account
and role memberships. Revoking a membership or disabling its role/account takes
effect on the next request even when a prior token or role cache exists.
Failed role or permission lookups deny access. Cold and warm legacy role context
is normalized to role-name strings without changing the disabled response shape.

`POST /api/languages/set` is admin-only while BM4 is enabled. An unauthenticated
login-page selector cannot persist the global language in that mode; readonly
users cannot write it either. No frontend language behavior is changed. With
BM4 disabled, the established public language behavior is retained.

## Database startup

The enabled initialization branch runs before legacy administrator updates.
Existing account IDs, names, password hashes, API tokens and memberships are
preserved. Existing databases require an active administrator binding; ordinary
accounts are never selected or promoted as a replacement.

The transaction adds the readonly role and its three permission bindings, but
assigns no account to that role automatically. Repeated migration is idempotent.
Fresh installations create their normal administrator and default API token in
one transaction. Token generation/persistence failure rolls the fresh seed back
so a later startup can retry. Existing nonempty tokens are never rotated.
Migration errors propagate through `InitDatabase` and stop API startup.

## Upstream hooks

- `internal/cmd/cmd.go`: use the shared production controller inventory, build
  the enabled exact catalog and register the guarded RBAC middleware.
- `internal/service/middlewares/rbac.go`: guarded role decisions and exact catalog.
- `internal/service/rbac/jwt.go`: shared exemptions and live enabled role lookup.
- `internal/service/rbac/permission.go`: permission primary-key join and active
  role/permission/account filtering.
- `internal/service/database_initialization/rbac.go`: enabled initialization
  branch before existing-account updates, including visible DDL failure.
- `internal/service/database_initialization/database_initialization.go`: return
  registered initialization errors to the existing startup caller.
- `internal/controller/batch_mail/batch_mail_v1_api_mail_send.go`: propagate both
  whitelist lookup failures through the existing send error handling.

New role-policy, migration, controller-inventory and test files stay downstream.
Dormant account/role management APIs, root campaign/tracking/proxy routes,
transport and dependencies are unchanged. Internal review notes are local review
material and are not part of this implementation document.

## Local validation and limits

Focused fixtures use only synthetic data and loopback PostgreSQL:

```sh
BM4_TEST_POSTGRES=true go test ./internal/service/okwhip/authz ./internal/service/okwhip/routes ./internal/service/database_initialization -count=1
```

The HTTP fixture runs actual JWT/RBAC middleware and the three original aggregate
handlers. Other protected routes stop at a side-effect-free sentinel after
permission checks; rejected calls cannot reach it. Existing API-key sends are
called with invalid keys to verify their own rejection and zero queue/contact
writes. No SMTP or sender worker runs. Migration fixtures cover new/existing
accounts, retries, rollback and preserved values. Tests read the original RBAC
DDL rather than defining a different schema.

Final all-package build, vet, Go test and original-Dockerfile image checks passed;
commands, counts, hashes and cleanup are in [BM4-VALIDATION.md](BM4-VALIDATION.md).
No production, real recipient or deployed RBAC acceptance is claimed here.
