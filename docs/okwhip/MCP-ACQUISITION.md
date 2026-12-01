# MCP controlled acquisition (opt-in)

Okwhip modification, 2026-12-01.

## Why a profile, not a new tool

Prospect search, Brave preview, AI screening/research and WhatsApp
acquisition snapshots already exist as native agent tools (the same services
the console uses). In production, though, the socket admits only the remote
read-only, draft and customer audit clients, and none of them may hold these
tools. So there was no native MCP path in production; driving the console
through MCP is not one.

This profile admits two dedicated clients with a closed list of the existing
tools. It adds no new business tool. The 15 remote read-only tools, the three
draft tools and the customer audit contract are unchanged, and no existing
token gains these scopes.

## Contract

Clients: `codex-acquire`, `claude-acquire`. Lifetime: exactly one day.
Flag: `BILLIONMAIL_OKWHIP_MCP_ACQUISITION=true` (with MCP, U1 and BM4). Without
the flag the clients cannot be issued or admitted, and live tokens are refused.

Closed list (`authz.AcquisitionMCPActions`), only those whose module is on:

| Area | Tools |
| --- | --- |
| Strategy | `sourcing_strategies_list`, `sourcing_strategies_get` |
| Local pool search | `sourcing_search_start`, `sourcing_search_get`, `sourcing_search_results` |
| Brave preview | `sourcing_search_config_status`, `sourcing_search_preview` |
| AI | `sourcing_ai_metadata`, `sourcing_ai_start`, `sourcing_ai_get`, `sourcing_ai_result`, `sourcing_ai_cancel` |
| WhatsApp acquisition | `whatsapp_acquisition_start`, `whatsapp_acquisition_get`, `whatsapp_acquisition_results` |

Not in the list, by design:
- external discovery (`sourcing_search_discover`), which stores provider results;
- WhatsApp transfer into identities;
- every identity, note, draft, task, consent or block write;
- company create/update/approve, import and suppression;
- every email or WhatsApp send.

## Hard limits (fixed in code)

These limits narrow the native tools. The native tools keep their own strict
arguments, idempotency keys, per-client daily search budget, AI run budget and
the 60-per-minute client rate limit.

| Limit | Value |
| --- | --- |
| Calls per token | 300 |
| Brave previews per token | 20 (Brave only, at most 10 results, non-empty query) |
| Local searches per token | 20 (at most 100 rows each) |
| AI runs per token | 5 (at most 10 companies each) |
| Pages fetched per AI research run | 10 in total, defaults included: a company with explicit URLs counts those (at most 10 explicit URLs in total), a company without them counts its home, contact and about pages (3) when it has a domain. Screening fetches none. The request is pre-checked, and the run's stored budget also records `max_pages` = min(strategy, 10) for these clients, so the runtime refuses the 11th page even when a domain is added after the pre-check. UI runs keep the strategy's own page budget. |
| WhatsApp snapshots per token | 20 (at most 100 rows each) |

- An explicit positive keyword (`include_all` or `include_any`, non-blank) is
  required for search, AI and WhatsApp starts.
- Starts and cancel need an idempotency key; a preview needs a request id.
- Calls are counted against the token after the call row is reserved, so
  concurrent calls can only be refused, never overrun. Refused calls count.
- A call over a limit returns 429.
- A refused preview never reserves a paid attempt.

Cancellation: `sourcing_ai_cancel` stops further research. Search, preview and
WhatsApp starts are bounded synchronous snapshots.

Revocation: revoking in the owner MCP page refuses the next request. Turning
the flag off refuses every acquisition token.

Brave stays ephemeral: the preview result is returned and not stored.

## Release steps (operator)

1. Merge the exact head and build the image once.
2. Precisely merge these files into the deployed runtime:
   - `deploy/production/state.py` and `deploy/production/core_entry.py` (flag validation);
   - `deploy/production/mcp/okwhip-mcp-relay` (two client IDs).
3. Set `BILLIONMAIL_OKWHIP_MCP_ACQUISITION=true` only when the owner wants the clients.
4. In the owner MCP page, select `codex-acquire` or `claude-acquire` and issue the token for one day.
5. Install a separate authorized-key line fixed to `okwhip-mcp-relay codex-acquire` (or `claude-acquire`), and a separate local SSH profile.

Rollback: set the flag to false and restart.

## Verification

```sh
cd core
UM_TEST_POSTGRES=true go test ./internal/service/okwhip/agenthttp -run TestAcquisitionMCP -count=1 -v
go test ./internal/service/okwhip/agent -run 'TestManagementProfileNamesStayStable|TestAcquisitionSocketGate'
cd frontend && node --test qa/mcp-acquisition.test.mjs
cd ../../mcp && npm test
python3 -m unittest qa/production-profile/test_mcp_acquisition.py
```

Desktop client acceptance and a real Brave call are not covered by these tests.

## Authorization inside the write transaction

Every call from `codex-acquire` / `claude-acquire` commits only after a check inside the same business transaction, made after any native lock wait (`managedLiveTx`). It checks three things:

- The token is unrevoked and unexpired, and still holds the action.
- The token has exactly one issue record.
- That issuer is still an active administrator.

The token, the issue record and the issuer's account, role-link and role rows stay share-locked until commit:

- A revocation, disabling or demotion committed first rolls the write back.
- One started later waits for the transaction to end.

The check covers database writes only. An external request made before the commit, such as a search preview, cannot be undone. Paid model and fetch calls in the AI runtime keep their own live authorization check before each request.
