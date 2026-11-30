# UM owner connection UI

Local implementation only. This page grants no access until an active owner
explicitly issues a credential. No real credential was issued, no desktop
configuration was written and no deployment was performed during this work.

## Original console integration

The original sidebar, header, Chinese locale, layout and existing modules remain.
`/outreach/mcp` is appended under 客户开发 beside the original 禁止联系 tab. Only
this group's tab wrapper is adapted; the shared route-tabs component is unchanged.
Both literal booleans `okwhip_u1_enabled === true` and
`okwhip_mcp_enabled === true` must be returned by the authenticated version read.
Off, missing, malformed or unavailable capability data hides the MCP tab; direct
navigation renders a disabled state with refresh. Flags do not establish roles.

The page reads the owner-management API. It accepts only exact, validated token
metadata and the Go-returned known `available_scopes` subset. Unknown metadata,
unexpected secret/verifier fields, missing scopes, 403 and connection failures
disable all management writes and show unknown/error state, never a fabricated
zero-count success. Empty successful results have their own invitation to issue.
The agent address must be canonical `127.0.0.1:<port>` with port 1024–65535,
matching the Go configuration; URL paths, other hosts and ambiguous forms fail.

## Explicit owner actions

Issuance retains `codex-desktop` and `claude-desktop` with their legacy scopes.
Separate `codex-search` / `claude-search` presets offer only the two new local
search status/preview scopes returned by Go, never legacy mail/WhatsApp/draft
permissions. A pure-legacy historical token with a colliding search client name
remains visible/revocable and is labelled as legacy; it is not migrated or given
new scopes. Mixed-family metadata is refused. Validity is 1–90 days (default30).
A checkbox and owner button are required. Any unrevoked
credential, including an expired one, must be explicitly revoked before replacement.
Revocation has a separate modal and checkbox. Cancel makes no mutation request.
Uncertain retries reuse the same idempotency key while input is unchanged; an
edited payload or a newly opened modal starts a new intent. Repeated clicks are
blocked while the request is outstanding. The backend independently authorizes
and validates these actions. Only `revoked=true` confirms revocation; a false
result keeps the error state and the same idempotent intent for retry.

Only the first successful `created=true` response can display a raw credential,
inside the issue modal for manual selection/copy. Component memory is cleared on
close, route leave and unmount, and a late response cannot restore it. The secret
is never put in a persisted store, log, URL or client configuration. A successful
idempotent replay with `created=false` shows an explicit unrecoverable warning:
the owner must revoke and replace if the initial secret was not saved.

Records show valid/expired/revoked status, scopes, issuance/expiry and last
successfully completed business call. Zero last-use time means 尚无成功调用.
The page explicitly labels desktop configuration unknown. Historical calls do
not imply online status or that both real desktops have been verified.

## Synthetic preview and verification

Use Node 24 and the existing frontend dependencies; no dependency was added.

```sh
cd core/frontend
node --test qa/*.test.mjs
python3 -m unittest discover -s qa/local-preview -p 'test_*.py'
pnpm build
node build-for-git.js
pnpm exec rsbuild build --config qa/local-preview/rsbuild.config.ts
python3 qa/local-preview/server.py --um --u2 --port 4360
```

`--um` is opt-in and also enables the U1 synthetic fixture. The fixture only
changes process memory, accepts the synthetic preview console session, and
returns a fixed display-only string that cannot authenticate. No real service is
forwarded. Sending, import, arbitrary MCP routes and real token endpoints are
refused. `--um-state disabled|forbidden|unavailable` supports honest failure-state
inspection. Original preview behavior is retained without `--um`.

2026-11-29 checks: all 22 Node tests and 25 Python preview tests passed. Changed
Vue/TS files passed ESLint. Normal build passed, copy passed, and all 250
normal-build files matched `core/public/dist` by path and SHA-256 in that same
build. Independent fixture build passed into `dist-local-preview` only.
No cross-rebuild hash stability is claimed.

`tsc --noEmit` still exits 2 with the same seven original TSX diagnostics as the
U2 worktree baseline; outputs are byte-identical. The affected existing files
are message utilities, EmailEditor `useNormalForm` and modal utilities. There is
no installed `vue-tsc`, so this is not a claim of full Vue template type checking.
All new production source files are below 300 lines. Browser screenshots and
real desktop MCP verification are recorded separately by the root integration.
