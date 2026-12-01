# MCP HTML email draft authoring

This is an opt-in capability, separate from the deployed read-only credentials.
It does not send email, generate AI content, search, read API keys, modify
contacts/settings/roles, delete templates or accept arbitrary paths/URLs/routes.

## Implementation tasks and acceptance

- [x] Three closed actions and schemas: `email_draft_create`, `email_draft_get`, `email_draft_update`.
- [x] Separate `codex-drafts` / `claude-drafts` client purpose; owner-issued tokens last exactly one day.
- [x] Existing clients, their 15 production read-only scopes and seven-day lifetime stay unchanged.
- [x] Shared template business functions; transactional metadata and audit; no duplicate template-write SQL.
- [x] Creation idempotency, client ownership, version/hash conditional updates, immutable template revisions and bounded payloads.
- [x] Existing Vue HTML preview sandbox grants only `allow-same-origin`, without scripts/forms/popups/top navigation.
- [x] Offline SDK contract and actual local SDK → Go → synthetic PostgreSQL acceptance.
- [ ] Independent review, image rebuild, release transaction and actual Codex/Claude client acceptance.

## Owner opt-in and runtime migration

The current `remote-readonly` mode remains the default. The new environment flag
`BILLIONMAIL_OKWHIP_MCP_DRAFT_AUTHORING` defaults to absent/false. Merely deploying
the code or migrating metadata does not issue tokens, add scopes to existing
tokens, install SSH keys or grant authoring access. No current token needs to be
revoked to use the separate authoring clients.

After review, the release operator must use the existing reviewed transaction:

1. Back up the current database and exact deployed runtime files. Build/attest
   the new **amd64** core/frontend image; retain the old immutable digest.
2. Apply the additive `okwhip_mcp_drafts` and `okwhip_mcp_draft_revisions` tables
   through normal MCP initialization. They contain ownership, request/result
   hashes, idempotency keys, logical names and revision metadata, never HTML.
   Existing template rows/scopes/accounts are not rewritten. Earlier draft rows
   remain readable; their current baseline is retained on the first write. No
   table is dropped and read operations perform no migration writes.
3. Precisely merge these runtime files with the actual deployed versions:
   `deploy/production/state.py` (optional flag and validation),
   `deploy/production/core_entry.py` (matching startup check), and
   `deploy/production/mcp/okwhip-mcp-relay` (two dedicated client IDs).
   **Do not replace the deployed runtime directory wholesale.** The compose,
   host firewall, SMTP closure and existing SSH key lines remain unchanged.
4. Explicitly set `BILLIONMAIL_OKWHIP_MCP_DRAFT_AUTHORING=true` in the validated
   private runtime environment. This needs MCP=true, U1=true and the existing
   `BILLIONMAIL_OKWHIP_MCP_MODE=remote-readonly`; no TCP listener is introduced.
5. In the owner MCP page select the distinct draft client and explicitly issue
   its three scopes for one day. The backend returns the new opt-in management
   profile `production-ssh-readonly-with-drafts`. Existing read-only clients still
   select only their old scopes for seven days.
6. Install a separate owner-approved authorized-key line fixed to
   `okwhip-mcp-relay codex-drafts` or `claude-drafts`, and a separate private local
   SSH profile/token file. Never repurpose an existing read-only credential or
   expose the one-time token in a repository, chat or command argument.
7. Verify both desktop clients with a synthetic draft, exact HTML/hash readback,
   conditional update and cross-client/send/configuration refusals. Engineering
   tests below do not prove desktop configuration is loaded.

Rollback: remove/false the opt-in flag and restart through the reviewed release
transaction; authoring fails closed while old read-only tokens continue to work.
Revoke only the new draft tokens explicitly. Preserve the metadata for audit;
no destructive down migration is required.

## Tool contract

`email_draft_create` takes `name`, `html`, `idempotency_key`. Name is nonblank and
at most 160 UTF-8 bytes; HTML is nonblank, valid UTF-8, no NUL and at most 32 KiB.
The idempotency key is 8–128 ASCII letters/digits/underscore/hyphen. Reusing it
with the same input returns the same template without another write; different
input conflicts. HTML is saved unchanged using the original HTML template type,
so image links, template variables and multilingual copy remain intact.

`email_draft_get` takes only a known positive stable `draft_id`. It can read only
templates created by that dedicated client. It cannot list the template library
or read templates created by the UI/other client, including the illustrated
delivery template that was already saved through UI MCP.

`email_draft_update` takes stable `draft_id`, `expected_version`, `expected_hash`,
`name`, `html` and `idempotency_key`. Obtain the version and `revision_hash` from
the last create/get response. Both must match under row lock for a new operation.
The hash covers logical name, actual native template name and exact HTML, so UI
edits also cause a conflict. Repeating the same complete request and key returns
the exact already-created version, even if a later revision exists. Changed
input under the same key conflicts. An owner UI edit of the replay target also
conflicts instead of silently returning a different result.

Every accepted update calls the shared template-create service to make an
**independent copy** with a new native `template_id`; it never updates or deletes
an earlier template. Only the client-owned draft metadata switches to that copy.
A campaign/API concurrently associated with an old template ID keeps its old
HTML. This guarantee does not depend on assignment writers sharing a lock or on
a check-before-update query. The draft ID stays stable. The native template name
is `<logical name> [MCP draft <draft_id> v<version>]` to satisfy the original
global unique-name constraint without changing other writers. Both names are
returned explicitly; logical names remain at most 160 UTF-8 bytes. The owner
selects the desired native version in the original template UI. Failed
transactions roll back the new copy, revision metadata and audit together.

Responses include stable `draft_id`, current `template_id`, logical `name`,
actual `template_name`, exact HTML, version, revision hash and `html_sha256` for source
verification. `delivery_enabled:false` describes this tool's absent delivery
capability, not a query of the global delivery configuration. Call audit retains
input/result hashes, tool and client provenance, never the HTML/token.

## Engineering verification

```sh
cd mcp
npm test                         # Node 24, locked existing dependencies
cd ../core
UM_TEST_POSTGRES=true UM_TEST_SDK=true UM_NODE_BINARY=/path/to/node24 \
  go test ./internal/service/okwhip/agenthttp -run 'TestDraft|TestMCPLocalBraveTwenty' -count=1 -v
```

The database fixture uses only a unique `mcpdraft_<nonce>` synthetic schema on
the existing local fixture service and drops that schema at cleanup. It does
not touch production or invoke paid providers/send services. SDK acceptance
reports `desktop_clients_verified:false` honestly.

The MCP local-search adapter/catalog now allow Brave 20 and other providers 10;
deployment must also include the separately reviewed provider/UI Brave-20 patch.
Storage rights and existing search-only token requirements are unchanged.
