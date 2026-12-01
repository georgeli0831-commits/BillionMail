# BillionMail MCP transport

This package adapts MCP to the fork's fixed loopback Go agent API. It contains
no tool-specific schema, authorization policy, database query or business rule.
Go supplies the tool catalog, verifies each bearer token, enforces scopes and
performs validation, audit and business operations.

## Runtime

Node **24** is required (`.nvmrc` records the tested patch version). Install from
this directory with the committed lock file:

```sh
npm ci
npm run check
npm test
```

`npm run build` emits ignored `dist/`. This package leaves the original core
Dockerfile unchanged. The fork's console changes and rebuilt assets are recorded
separately in [UM UI](../docs/okwhip/UM-UI.md). Node is a separate local runtime,
not a deployment image.

- `@modelcontextprotocol/sdk` is pinned to **1.32.2**, MIT licensed.
- Its `zod` peer is pinned to **4.6.7**, MIT licensed; it is used by the SDK for
  protocol validation, not to define a second copy of the Go business schema.
- The repository's AGPL notices remain in force for the fork's own code.
- Direct dependency licence text is retained in [third-party notices](THIRD_PARTY_NOTICES.md).
- `.npmrc` affects this package only and uses the official npm registry.

## Local modes

The Go service must be enabled and listening at `http://127.0.0.1:18951`.
`BILLIONMAIL_OKWHIP_MCP_CORE_ORIGIN` can select another **literal loopback port**,
but not a hostname, public address, path, userinfo or query.

**Stdio:** configure a real MCP host to launch Node with the absolute path to
`mcp/dist/stdio-main.js`. The owner supplies a private0600
`BILLIONMAIL_OKWHIP_MCP_TOKEN_FILE`, or retains the original
`BILLIONMAIL_OKWHIP_MCP_TOKEN` environment mode. Defining both refuses startup.
The credential must come from the owner's token UI; never put it in command
arguments, source, screenshots or chat. Stdio opens no listener and writes only
MCP JSON-RPC to stdout. The optional fixed-container Docker bridge and separate
search-only token presets are described in [local search bridge](LOCAL-SEARCH-BRIDGE.md).

**Streamable HTTP:** run `npm run start:http`. It binds only
`127.0.0.1:18952`, exact path `/api/okwhip/mcp`, and forwards each request's
Authorization header unchanged. `BILLIONMAIL_OKWHIP_MCP_HTTP_PORT` selects another
positive port. Host must match that literal address and port; Origin, if present,
must match its HTTP origin. Go decides token validity; console cookies are not
forwarded. No privileged token is stored in this process.

Neither mode changes client configuration or grants access. Real Codex/Claude
calls and cross-readback must be recorded separately after the owner configures
the clients. The package's synthetic tests are not desktop takeover evidence.

## Limits and protocol compatibility

Requests/stdio frames are limited to 4 MiB plus 4096 envelope bytes; Go
responses to 16 MiB. Individual Go tools enforce smaller business limits.
HTTP allows at most eight active requests. Fixed Go
requests have an 8-second deadline, HTTP processing 12 seconds, request headers
5 seconds and incoming bodies 15 seconds. Redirects, environment proxies and
arbitrary backend paths are never followed. No raw token, input, response or
database cause is written to diagnostics.

The approved SDK v1 release negotiates its supported **2025-era MCP versions**.
HTTP uses its official stateless pattern: a new server/transport per request,
no sessions or token cache, direct JSON responses. It does not claim SDK v2 or
the revised 2026-07-28 protocol. See [transport details](../docs/okwhip/UM-TRANSPORT.md).

Closing HTTP connections and stdio cancellation abort in-flight backend requests
where possible. A separate v1 HTTP `notifications/cancelled` POST does not share
the earlier stateless server's request controller; that notification alone is
not proof a write was withdrawn. After a disconnect or uncertain response, use
the original idempotency key and read back through Go. No transport can undo an
already committed operation.

## Optional email draft authoring

The separate, owner-enabled `codex-drafts` / `claude-drafts` purpose offers only
HTML draft create/get/conditional-update tools for one day. Existing remote
read-only clients keep their original scopes. It never sends, searches, calls
AI, reads provider keys or modifies contacts/configuration. See
[the opt-in and release runbook](../docs/okwhip/MCP-DRAFT-AUTHORING.md).
