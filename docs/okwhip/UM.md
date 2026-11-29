# UM: local MCP foundation

UM adds five scoped tools to the fork while retaining its original Chinese
console. The [approved contract](UM-PLAN.md) distinguishes engineering checks
from actual Codex/Claude desktop acceptance. No production deployment, real
mail, external AI, paid source or WhatsApp account is enabled by this work.

## Business operations

| Tool | Scope |
| --- | --- |
| `suppression_check` | Check one explicit address; no list enumeration. |
| `suppression_add` | Add an email/domain rule with reason and idempotency key. |
| `get_task_overview` | Aggregate marketing statistics. |
| `get_api_overview_stats` | Aggregate API statistics. |
| `get_task_send_count_summary` | A known task's counts/rates; no minute or recipient rows. |

Statistics default to seven days and allow at most 31 days per request. Tool
definitions and exact schemas come from Go. Unknown/case-alias/duplicate/null
arguments are rejected. MCP cannot send, schedule, remove a suppression, import,
list contacts/policies, change credentials/settings or delete data. Strategy,
candidate, versioned authoring/assets and translation tools require the later
U3/U7 services; no placeholder tools are advertised.

The UI and MCP call the same Go application functions. Suppression writes keep
the original normalization, locking, provenance and idempotency; the MCP call
completion commits in that same transaction. Agent source/actor is generated
from the verified client. Database failures do not become successful zero
statistics. Normal original controller bytes remain unchanged; see
[shared-service verification](UM-SERVICES.md).

## Components and configuration

Only literal `BILLIONMAIL_OKWHIP_MCP_ENABLED=true` enables UM. It requires U1
and BM4. Invalid configuration/migration/listener startup fails startup; the
feature is not enabled in production by this PR.

- Go binds a separate `127.0.0.1:18951` listener. Optional
  `BILLIONMAIL_OKWHIP_MCP_AGENT_PORT` changes only its port (1024–65535).
  Its catalog/call endpoints accept only agent bearer tokens, not console
  cookies or JWTs, and never enter the main public API exemption list.
- The repo-owned [Node transport](../../mcp/README.md) uses Node 24 and official
  SDK `1.32.2`. `npm ci` installs its locked dependencies. HTTP binds loopback
  port 18952 at `/api/okwhip/mcp`; stdio opens no listener. Fixed Go targets,
  exact Host/Origin, request/response limits and cancellation protect transport.
- The original Go/toolchain, core Dockerfile and mail stack remain unchanged.
  Node is a separate local process. A production topology, network namespace,
  lifecycle and Access ingress must be explicitly designed before deployment;
  the Go image build alone does not package or verify that topology.

The UI only calls the original Go API. It does not make browser writes to D1,
call Node directly, or write Codex/Claude configuration files.

## Credentials and operations

The original `客户开发 → MCP 接入` page lets an active administrator issue and
revoke per-client credentials with explicit confirmation. No startup migration
creates accounts or tokens. Each explicit issue creates a constrained agent
identity, with no usable console password. Only a token verifier is stored.
The secret appears once in component memory; closing/leaving clears it.
An idempotent replay returns metadata without recovering the secret. If it was
lost, revoke and issue a new one. Expired unrevoked tokens also require revocation
before replacement.

Every action rechecks active account/agent role, token expiry/revocation and
scope. Mixing an admin role into an MCP account grants no extra tool. Durable
limits allow 60 business calls per client per UTC minute; refusal is explicit
and audited. Call logs store input hashes and result references, not secrets or
full arguments/responses. Audit failure prevents business writes. Recent
successful use is historical activity, not an online/configuration claim.
See [identity details](UM-AUTH.md) and [console behavior](UM-UI.md).

## Acceptance and limits

Official SDK clients over HTTP/stdio have an engineering test against actual
Go/PG services. Stub transport tests, HTTP tests and screenshots are separate
evidence. None proves that an actual desktop client has loaded the server.
The [engineering validation](UM-VALIDATION.md) records final regressions and
the separate [manual workbench guide](UM-DESKTOP-ACCEPTANCE.md) prepares the
owner's last configuration step. Actual Codex and Claude must each invoke all five tools, cross-read the other's
synthetic suppression and match their audited token/client identities before
that acceptance step is marked complete. The owner supplies each client's
token and performs any required client reload; secrets are never sent in chat.

The existing seven TSX diagnostics and the console's inherited 1100px minimum
width remain documented. No full TypeScript or mobile-responsive pass is
claimed. Full implementation tests/image evidence and actual desktop acceptance
must be reported separately.
