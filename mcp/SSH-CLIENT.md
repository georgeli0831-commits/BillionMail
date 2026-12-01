# Production desktop stdio client over SSH

This transport adds no listener. Each desktop request starts one fixed
`/usr/bin/ssh` process, sends one bounded JSON envelope on stdin, reads one
response and exits. It never receives a shell, Docker command, URL, HTTP header
or container selector from the MCP caller. The server relay and Go production
profile remain separately reviewed deployment components.

The production server must provide the `okwhip-mcp` restricted account, with two
distinct authorized keys. Each key must force its own root-owned relay identity:
`claude-remote` or `codex-remote`. No PTY, forwarding, agent forwarding, user rc,
arbitrary command or password login is permitted. The relay must require
`SSH_ORIGINAL_COMMAND` to equal `okwhip-mcp-v1`. Its destination is fixed by the
server; the client does not choose or inspect Docker targets. A profile field is
an operator label, not an authorization claim; server-side key binding and Go
token verification establish identity.

## Private files and desktop configuration

Build with Node 24 and the pinned lockfile: `npm ci`, then `npm run build`.
Prepare a separate profile, restricted SSH key, pinned known-hosts file and
agent-token file for each desktop. Files must be owned by the current Mac user,
mode `0600`, regular single-link files, with no symlink in any parent path.
Verify the server host key through an independent trusted channel. This code
does not discover keys or accept an unknown host key. The private SSH key is
never read by Node; only OpenSSH consumes it locally.

Example **placeholder** profile (replace only in a private local file):

```json
{
  "version": 1,
  "host": "vps.example.com",
  "port": 22,
  "user": "okwhip-mcp",
  "client_id": "codex-remote",
  "identity_file": "/Users/OWNER/.ssh/okwhip_mcp_codex",
  "known_hosts_file": "/Users/OWNER/.ssh/known_hosts_okwhip_mcp"
}
```

For Claude use `claude-remote` and its separate restricted identity file. Do not
use the maintenance/root key. Profile paths are absolute and canonical, without
whitespace, quotes, percent expansion or backslashes. The port is an explicit
integer and the host is an explicit IPv4 address or lowercase DNS name.

The desktop starts Node with `dist/stdio-main.js`. Its configuration contains
paths only:

```json
{
  "command": "/ABSOLUTE/NODE24/bin/node",
  "args": ["/ABSOLUTE/BillionMail/mcp/dist/stdio-main.js"],
  "env": {
    "BILLIONMAIL_OKWHIP_MCP_SSH_PROFILE_FILE": "/PRIVATE/profile.json",
    "BILLIONMAIL_OKWHIP_MCP_TOKEN_FILE": "/PRIVATE/agent-token"
  }
}
```

SSH mode rejects `BILLIONMAIL_OKWHIP_MCP_TOKEN` and requires the token file. Do not
set the Docker-profile or core-origin variables alongside the SSH profile. A
bad/missing profile never falls back to another transport. The existing token
provider re-reads the token file after owner rotation. No token appears in SSH
argv, subprocess environment or diagnostics. Per-client access, seven-day
validity, read-only scopes and revocation must be enforced by Go, not by this
adapter's displayed tool list.

## Relay wire contract v1

Catalog stdin, with no additional fields:

```json
{"version":1,"operation":"catalog","authorization":"Bearer bmcp_<43 URL-safe characters>"}
```

Call stdin adds only `tool` and `arguments`. Tool names match
`^[a-z][a-z0-9_]{0,63}$`; arguments encode to at most 64 KiB and the complete
envelope is at most 80 KiB. The adapter serializes JSON itself, so requests have
no duplicate envelope keys. The relay must reject unknown/duplicate keys and
must construct any client-binding header itself.

The relay returns exactly `{"version":1,"status":200,"body":...}`; body is
the original Go catalog or call JSON. All HTTP statuses use this envelope and
exit zero. A call response has exactly one `result` property; catalog metadata
is parsed using the official SDK schema. Non-200 responses expose only known
safe Go error codes. No redirect is followed. Invalid local input exits 64
(`INVALID_ARGUMENT`); other SSH/local failures map to `UNAVAILABLE`, with no raw
stdout/stderr cause disclosed.

The whole operation has one deadline of at most eight seconds and no retry.
Responses are capped at 16 MiB plus 64 envelope bytes; SSH stderr is discarded
and capped at 8 KiB. Cancellation terminates the SSH process, with a 250 ms kill
fallback. Server relay cancellation/deadlines are independent requirements.

## Acceptance boundary

Unit tests use synthetic files and an injected process boundary; they do not
connect SSH or read production credentials. Existing loopback SDK tests prove
protocol regressions only. Production acceptance still requires both real
desktops to list tools and call an allowed tool, correct per-client audit, write
denials, key/token mismatch denials, expiry and independent revocation. Passing
these local tests does not claim those deployment checks have happened.
