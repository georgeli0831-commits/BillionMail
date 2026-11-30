# Local search credentials and fixed Docker stdio bridge

Source and synthetic fixtures only: no real token issuance, provider request,
desktop configuration, running-instance change or deployment was performed.
The Go-owned [search contract](../docs/okwhip/MCP-LOCAL-SEARCH.md) is authoritative.

Use a separate owner-issued identity for each search client:
`codex-search` or `claude-search`, with only
`sourcing_search_config_status` and `sourcing_search_preview` (a smaller subset
is allowed). Existing desktop/WhatsApp/draft tokens retain their original scopes.
A historical pure-legacy token with a colliding search client name is displayed
as a legacy credential; the owner must explicitly revoke it before replacement.
Nothing silently adds scopes, renames identities or migrates stored tokens.

Status has zero provider requests and exposes redacted configuration plus this
client's local attempt-reservation budget, never a Key or provider account
balance. Preview requires an explicit provider, count 1–10, `confirm:true` and a
new `request_id` (8–128 letters/digits/underscore/hyphen). Use `query`, or an
explicit company `domain` for Hunter. It may charge, returns temporary unverified
sources, performs no automatic retry and stores no result/company/contact/send
queue. A repeated request ID is refused, including uncertain prior outcomes.
Cancellation is not proof billing stopped or the provider request was withdrawn.

An operator must explicitly configure
`BILLIONMAIL_OKWHIP_MCP_SEARCH_DAILY_LIMIT` (example `5`) in the separately
reviewed local profile. Missing/invalid configuration denies preview; it never
defaults to unlimited. The unit is `local_client_attempt_reservations`, not
provider credits. This document does not change runtime environment variables.

## Private token file

Prefer `BILLIONMAIL_OKWHIP_MCP_TOKEN_FILE=/canonical/absolute/private/token`.
The owner saves the one-time token locally using a trusted editor/input; never
put its value in shell arguments/history, chat, source or screenshots. The file
must be owned by the current OS user, regular, mode **0600**, one link, no
symlink in its path, with a 1–512 character bearer token and at most one final
LF/CRLF. Files/FIFOs are opened NOFOLLOW+NONBLOCK, read with a fixed bound and
checked again for changes. A file is re-read per authorization, allowing an
explicit owner rotation; no credential file or privileged token is created by
the SDK. A missing/unreadable/unsafe file fails closed with generic diagnostics.

The original `BILLIONMAIL_OKWHIP_MCP_TOKEN` environment mode remains available.
If both token variables are defined (even one empty), startup refuses rather
than selecting one. There is no file-to-environment fallback.

## Fixed Docker bridge

Use `BILLIONMAIL_OKWHIP_MCP_DOCKER_PROFILE_FILE` only for the separately reviewed
local core+guard profile whose agent listens at **127.0.0.1:18951 inside that
network namespace**. Do not also set `BILLIONMAIL_OKWHIP_MCP_CORE_ORIGIN`.
The profile is another private owner0600 regular file, with exactly these keys:

```json
{
  "version": 1,
  "docker_host": "unix:///canonical/local/docker.sock",
  "project": "reviewed-compose-project",
  "core_id": "<full-64-hex-container-id>",
  "core_name": "<exact-name>",
  "core_image": "sha256:<full-image-id>",
  "guard_id": "<full-64-hex-container-id>",
  "guard_name": "<exact-name>",
  "guard_image": "sha256:<full-image-id>",
  "net_namespace": "net:[<reviewed-inode>]"
}
```

These placeholders intentionally fail validation. An operator must obtain and
review actual IDs, names, image IDs, Compose project/service labels and both
`/proc/self/ns/net` values; this SDK never selects a container by a loose name,
searches for a replacement or fills the profile from running user state. Recreate
or image/namespace change requires an explicit profile review and client restart.

Each request uses the fixed `/usr/local/bin/docker` binary, a fresh private empty
CLI config directory, explicit Unix endpoint and no inherited Docker context or
credential environment. Selected inspect metadata must match both immutable
targets; it does not collect Config.Env or mount contents. Core must share the
specified guard namespace, have capDrop exactly ALL/capAdd exactly one NET_BIND_SERVICE
(Docker may report the equivalent name CAP_NET_BIND_SERVICE), no privileged mode or
Docker-socket/parent mount. Neither target may use host networking or published
ports. Fixed `/bin/busybox readlink /proc/self/ns/net` must match for both IDs.
Only then does fixed `docker exec -i <core-id> /usr/bin/curl --disable --config -`
read a generated config on stdin for the two fixed Go catalog/call paths. No
shell, arbitrary command, URL or token argv/env is accepted. Curl disables ambient
curlrc, proxies and redirects; response limits and generic error codes remain.
Tool schemas and authorization still come from Go, not a local tool allowlist.

The SDK's entire inspect/namespace/HTTP operation has one **8-second** deadline;
curl has 7 seconds and Go preview 6 seconds including broker work. Existing
transport/tool deadlines remain unchanged (Go entry10s; legacy HTTP transport12s).
Caller cancellation closes the local CLI where possible; remote curl/Go deadlines
bound remaining work. This is not a guarantee a paid action was cancelled.

The bridge adds no listener/port, socket mount in core, network rule or guard
exception. The trusted local SDK process itself needs Docker access; token
scopes cannot limit unrelated Docker/filesystem tools separately available to
the host application. Only the reviewed SDK bridge constrains these calls.

## Manual client configuration template

Use one private token/profile per approved client, with an absolute Node24 path:

```json
{
  "command": "/absolute/node24/bin/node",
  "args": ["/absolute/reviewed/mcp/dist/stdio-main.js"],
  "env": {
    "BILLIONMAIL_OKWHIP_MCP_TOKEN_FILE": "/canonical/private/client-search.token",
    "BILLIONMAIL_OKWHIP_MCP_DOCKER_PROFILE_FILE": "/canonical/private/client-search-profile.json"
  }
}
```

This template is not installed or evidence of a Codex/Claude connection. A real
owner must configure the client after review, first call status, then explicitly
choose any paid preview. No unified email/Google/Access login change is included.

`npm test` uses synthetic private files, disposable loopback servers, official
SDK clients and injected Docker-runner metadata/argv fixtures. It does not access
the user's Docker daemon or prove real container/client/provider connectivity.
