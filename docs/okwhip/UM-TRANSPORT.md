# UM protocol transport

The approved split is a Go business boundary plus this repo's separate `mcp/`
Node 24 package. The package pins official TypeScript SDK **1.32.2** and its zod
peer **4.6.7**, both MIT licensed, using `package-lock.json` and `npm ci`. No core
Go version, original Dockerfile or frontend asset is changed by this package.

## Fixed Go contract

| Request | Body / result |
| --- | --- |
| `GET /api/okwhip/agent/v1/catalog` | `{ "tools": [...] }` containing Go-owned standard MCP tool metadata and JSON schemas. |
| `POST /api/okwhip/agent/v1/call` | `{ "tool": "...", "arguments": {...} }` → `{ "result": ... }`. |
| Refusal | HTTP status plus `{ "error": { "code": "...", "message": "..." } }`. |

The adapter preserves tool definitions, schemas and arguments; it neither defines
a business schema nor selects allowed tool names. Unknown tools still reach Go
for refusal. Standard SDK protocol schema validation is separate from business
validation. Structured object results are emitted as standard `structuredContent`
plus a text JSON representation; other JSON results use text content.

Only these closed Go error codes may be returned as `safe_code`:
`UNAUTHORIZED`, `FORBIDDEN`, `INVALID_ARGUMENT`, `CONFLICT`, `RATE_LIMITED`,
`UNAVAILABLE`. Node discards every backend error message/cause and uses a generic
message. Unknown codes become `UNAVAILABLE`; rate limits never become success.
There are no arbitrary target, method, URL, path or SQL forwarding controls.

The Go origin is validated against literal `http://127.0.0.1:<positive-port>`.
The HTTP client uses a direct Node request with no proxy discovery, keep-alive
pool or redirect following. Tokens are accepted only as transient request
headers, the original owner-provided stdio process environment, or an explicitly
configured owner0600 token file. The adapter creates no credential/session/cache
file or privileged bearer. The optional reviewed Docker stdio bridge opens no
listener and leaves the original loopback HTTP mode unchanged; see
[its file, target and namespace checks](../../mcp/LOCAL-SEARCH-BRIDGE.md).

## HTTP and stdio boundaries

HTTP listens only on `127.0.0.1:18952` by default and exposes the exact
`/api/okwhip/mcp` POST path. It rejects Host and Origin independently, including
ambiguous duplicate Authorization headers. A valid Host does not excuse a bad
Origin. No CORS wildcard, forwarded-host trust or cookie forwarding is added.
Before initialization/notification handling, Go's catalog read verifies the
bearer; the response is discarded rather than cached as local permission data.

Consequently a normal HTTP tool call makes a catalog/authentication request plus
its business call to Go: two backend requests rather than one. Initialization
and notification requests also perform the catalog check. This local overhead
is intentional; catalog reads do not reserve a business-call quota entry.
Production capacity planning must include these authentication reads.

Every HTTP request has its own official SDK server and stateless transport.
This avoids cross-client server/transport reuse. Stdio uses one server for its
single process/client and opens no port. The SDK's own `maxBufferSize` option
limits its stdio buffer; stdout is reserved for protocol frames. Signal, EOF,
transport-close and invalid-frame paths close the protocol without printing
input or credential values.

| Bound | Limit |
| --- | --- |
| HTTP body / stdio buffer | 4 MiB + 4096-byte envelope; individual Go tool limits still apply |
| Go response | 16 MiB; covers bounded 50-strategy pages and 200-evidence company detail |
| Go request | 8 s |
| HTTP processing | 12 s |
| Request headers / incoming request | 5 s / 15 s |
| Active processed HTTP requests / connections | 8 / 64 |

## Compatibility and cancellation

SDK v1.32.2 remains the explicit project choice for existing client
compatibility. It negotiates its supported 2025-era revisions and follows the
v1 official stateless example. The current 2026-07-28 revision and SDK v2 have a
different request model. This implementation does not claim that newer protocol
revision or automatic migration.

Actual SDK tests verify that HTTP client closure aborts an active backend
request, and that stdio's explicit cancellation reaches its persistent server's
abort signal. HTTP v1 cancellation notifications are separate POST requests;
fresh stateless instances do not share their in-flight request controllers.
The notification alone must not be called a confirmed rollback. Go deadlines,
transaction semantics, idempotency and readback remain the source of truth.

## Verification scope

The package's engineering tests use disposable loopback **synthetic stubs**.
They cover official SDK HTTP/stdio initialization, schema preservation, dynamic
catalogs, concurrent-client isolation, forwarding/refusals, fixed-target and
Host/Origin limits, time/body/response limits, redirects, cancellation/closure,
stdio framing and credential/error probes. They do not prove Go authorization,
PostgreSQL atomicity or actual desktop-client takeover; those are separate UM
integration checks owned by the integrating agent.

`mcp/test/actual-core.mjs` is a separate opt-in engineering script, excluded from
the default stub suite. A Go test must supply its live disposable-schema handler
origin and two temporary fixture tokens via `UM_ACTUAL_CORE_ORIGIN`,
`UM_ACTUAL_TOKEN_HTTP` and `UM_ACTUAL_TOKEN_STDIO`. It uses official SDK clients
over both real transports, calls the five Go tools, checks fixed fixture
statistics, cross-reads synthetic suppressions, verifies Go-derived actor/source,
retries an idempotent write and verifies forbidden/unknown parameters are refused.
Its only success output is count/status metadata with
`desktop_clients_verified: false`; errors report a fixed stage without private
values. The root Go test owns PG readback and schema cleanup. Adding this script
is not itself evidence that the real Go/PG test has passed.

No client configuration, real bearer token, deployment, actual mail, external AI
request or WhatsApp number is part of this transport implementation.

Primary references checked 2026-11-29:

- [SDK v1 package/version and MIT licence](https://github.com/modelcontextprotocol/typescript-sdk/blob/v1.x/package.json)
- [Official stateless v1 example](https://github.com/modelcontextprotocol/typescript-sdk/blob/v1.x/src/examples/server/simpleStatelessStreamableHttp.ts)
- [Official low-level Server API](https://github.com/modelcontextprotocol/typescript-sdk/blob/v1.x/src/server/index.ts)
- [v1 stdio buffer implementation](https://github.com/modelcontextprotocol/typescript-sdk/blob/v1.x/src/server/stdio.ts)
- [Current Streamable HTTP security and compatibility](https://github.com/modelcontextprotocol/modelcontextprotocol/blob/main/docs/specification/2026-07-28/basic/transports/streamable-http.mdx)
