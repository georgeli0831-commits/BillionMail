# UM implementation contract

Approved by Claude desktop messages 133/134 on 2026-11-29, following the
owner's requirement for real Codex and Claude MCP takeover. This is local
development only; it grants no client access and performs no deployment.

## Runtime and transport

- `BILLIONMAIL_OKWHIP_MCP_ENABLED` is literal-true, default off. Enabled startup
  requires BM4 and U1. Core Go/toolchain and the original Dockerfile stay unchanged.
- Go agent catalog/call endpoints run on a separate `127.0.0.1` listener. They
  accept only MCP bearer tokens, never console JWTs or session cookies. They are
  not added to the main public API exemption list.
- A repo-owned `mcp/` package pins official TypeScript SDK `1.32.2`, uses Node 24,
  `package-lock.json` and `npm ci`. It only adapts protocol. Go owns schemas,
  tool names, identity, permissions, validation, rate limits and business logic.
- Streamable HTTP binds only `127.0.0.1`, validates exact Host/Origin and uses
  `/api/okwhip/mcp`. Stdio opens no port. Both forward only to fixed loopback
  Go catalog/call paths; no arbitrary URL, method, API or SQL proxy exists.
- Node forwards bearer tokens unchanged, does not cache or log them and holds
  no privileged credential. Go refusal becomes a generic protocol error.

## Identity, actions and owner controls

- Per-client random tokens are stored only as SHA-256 verifiers, with reference,
  client/account ID, exact scopes, expiry and revocation. Every business request
  checks token, active account, current BM4 `agent` role, scope and closed action
  allowlist. Mixed admin roles do not expand an MCP principal's permissions.
- Shared action authorization distinguishes trusted UI and verified MCP
  principals. Unknown actions fail closed. Existing UI permissions remain.
- Only an active UI administrator can issue or revoke a token. Add a Chinese
  connection page in the original shell with explicit confirmation and a
  one-time token display. No MCP self-issue, scope change or owner action tool.
- Do not auto-bind existing users or generate credentials at startup. Any
  constrained agent identity is created only through the owner's explicit UI
  action; fixture identities exist only in disposable test schemas.
- Tokens for actual desktop configurations are entered by the owner. Report
  only configured/unconfigured; never send tokens to Claude or publish them.

## First five real tools

1. `suppression_check`
2. `suppression_add` (no source/actor argument; Go sets `agent:<verified-client>`)
3. `get_task_overview`
4. `get_api_overview_stats`
5. `get_task_send_count_summary` (no raw minute rows or recipient data)

UI and MCP use the same Go application functions. Extract statistics from the
existing controllers without copying SQL; prove normal original response bytes
remain unchanged. Query errors must not become fabricated MCP zero values.
Every write requires idempotency. Keep the suppression transaction, normalized
keys, first provenance and dispatch locks. MCP has no list/remove/import,
sending/scheduling, settings, raw logs, contacts or deletion tool.

## Audit and rate limits

Every business call records client/token reference, tool, input hash, result
status/reference and timestamps, without raw credentials or full inputs/outputs.
Use durable PG limits shared between transport processes; over-limit returns an
explicit error and never bypasses enforcement. Audit failure causes zero
business writes. Successful suppression mutation and call completion commit
together; no uncertain post-commit audit error may masquerade as a failed write.

## Verification

- Real PG policy matrix: admin/readonly/agent, inactive/revoked/missing scopes,
  mixed roles, unknown actions, idempotency conflict/replay, concurrency,
  atomic audit failures and limits. Use the shared PG lease and `-p 1`.
- Engineering tests: SDK over HTTP and stdio to actual Go/PG, transport security,
  time/body limits, disconnect/restart, no credential leakage. These are
  engineering tests, not the required desktop-client verification.
- Full Go build/vet/regression, frontend build, original image, independent
  review and original Chinese-console screenshots before delivery.
- Actual Codex and Claude each call the five tools and cross-read the other's
  synthetic suppression; audit must identify the correct client. If client
  reload/owner token entry is pending, label this step pending honestly.
- U3/U7 will add real strategy/candidate/draft/asset/language/version tools and
  the full takeover scenario. Do not expose placeholder tools before services
  exist. No real mail, AI request, WhatsApp number or paid data is used.
