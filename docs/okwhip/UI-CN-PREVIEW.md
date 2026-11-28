# Original Chinese UI: local synthetic preview

This preview builds the original Vue/Naive UI frontend with its Chinese UI
changes. It does not implement a replacement dashboard. All data is synthetic;
the displayed version explicitly says **本地合成预览**. No real email, AI call,
customer lookup, credentials, SMTP stack or production server is used.

## Build and run

From `core/frontend/`, with the original lockfile dependencies installed:

```sh
pnpm exec rsbuild build --config qa/local-preview/rsbuild.config.ts
python3 qa/local-preview/server.py
```

Open `http://127.0.0.1:4360/`. Synthetic login:

- Username: `preview`
- Password: `synthetic-preview`

The separate build writes `dist-local-preview`, not the normal production
output. Its `SERVER` and API base are explicitly local. Do **not** use the normal
upstream development proxy for this preview. No production build configuration
is changed by the fixture config.

## Available read fixtures

- Original five backend language choices (Chinese, English, Japanese, German,
  Turkish); German/Turkish retain the original English frontend fallback.
  Language changes affect only the local
  fixture process memory and survive browser reload until the process stops.
- Synthetic login and no-CAPTCHA response.
- Overview charts, a synthetic domain and an explicit synthetic version marker.
- HTML, module and AI template list entries; HTML/source and preview image are
  local. The module entry starts from the original editor's default block layout.
- Existing AI template page with a fixed synthetic two-message history and a
  disconnected model. The saved example is explicitly labelled as a fixture,
  not an actual AI output. The domain chooser has one synthetic brand domain;
  AI configuration remains disconnected and no create/generation write is allowed.
- Contact groups, empty contacts/tags and original import-dialog inputs.
- AI model settings with a disconnected provider and no API key.
- Original marketing tasks, Send API, mailboxes, SMTP, operation/error logs and
  settings/subtabs return exact synthetic read DTOs or empty lists. No actual
  server, mailbox, relay credential or system configuration is exposed.

The fixture is an exact allowlist. A few original read APIs use POST and are
explicitly listed. Every send, save, restart, delete, real AI request, upload or
unrecognised API is rejected; the fixture never forwards requests. No arbitrary
HTTP proxy exists. No data is persisted. The server binds `127.0.0.1`, rejects
foreign Host/Origin values, and sends a same-origin CSP that blocks external
connections and image loading. Original help links still exist but should not
be clicked during the isolated preview.

## Boundary verification

```sh
python3 -m unittest discover -s qa/local-preview -p 'test_server.py' -v
```

These tests start an ephemeral loopback server and verify assets/SPA routes,
synthetic data, memory-only language selection, refusal of write APIs and
Host/Origin restrictions. They do not stand in for production authentication,
mail delivery, the future MCP integration or two real client connections.

Actual browser screenshots and interaction verification are recorded separately
by the integrating reviewer. A visible editor does not claim that a save or
generation request succeeded; those requests are intentionally rejected here.
