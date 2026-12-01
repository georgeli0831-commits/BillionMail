# MCP controlled import and classification (opt-in)

Okwhip modification, 2026-12-01.

## Why a separate profile

Customs import (and other parsed-row imports), batch reads and classification
evidence already exist as native agent tools; the console uses the same
services. In production, though, the socket admits only the remote read-only,
draft, customer audit and acquisition clients, and none of them may hold these
tools.

The acquisition profile deliberately excludes them, because they write data.
This is a separate short-lived profile for data operations. The remote
read-only (15), draft (3), customer audit and acquisition profiles are
unchanged, and no existing token gains these scopes.

This profile does not cover everything in the module. See "Not in the list"
below.

## Contract

- **Clients:** `codex-import`, `claude-import`.
- **Lifetime:** exactly one day.
- **Flag:** `BILLIONMAIL_OKWHIP_MCP_IMPORT=true`, together with MCP, U1 and BM4.
  Without it the clients cannot be issued or admitted, and live tokens are refused.

Closed list (`authz.ImportMCPActions`):

| Area | Tools |
| --- | --- |
| Read | `sourcing_strategies_list`, `sourcing_strategies_get`, `sourcing_batches_list`, `sourcing_batch_companies`, `sourcing_companies_list`, `sourcing_companies_get` |
| Import | `sourcing_import_preview`, `sourcing_import_commit` |
| Classification | `sourcing_evidence_add` (classification fields only) |

What the native tools already guarantee:
- Imports use the `mcp_rows` source and accept no files.
- A commit is atomic and keeps source evidence and the immutable row links.
- Duplicates are only suggested.
- Candidates are never approved.

Classification is added as a new evidence row, for one of these fields:
- `company_type` or `company_type_label`;
- `business_type`;
- `industry` or `category`;
- `products` or `product`;
- `hs_codes`.

Company fields are never overwritten. The native evidence path does move a
`candidate` to `review` and bumps the company version, as it does in the
console. A sourced value that contradicts the record is reported by the
customer audit as `conflicting_*` for manual review.

Not in the list, by design:
- company create, update, exclude and approve;
- contacts;
- the customs default strategy (owner UI);
- label taxonomy writes (UI only);
- suppression;
- WhatsApp;
- every send.

## Hard limits (fixed in code)

| Limit | Value |
| --- | --- |
| Calls per token | 300 |
| Import previews per token | 20 |
| Import commits per token | 4 |
| Rows per preview or commit | 500, so at most 2,000 committed per token |
| Classification evidence per token | 200 (value at most 500 characters, non-blank) |

How the limits are applied:
- Commit and evidence calls need an idempotency key. The same key replays the
  same batch.
- Calls are counted after the call row is reserved, so concurrent calls can be
  refused but never overrun a limit. Refused calls count too.
- A call over a limit returns 429.
- The native limits still apply: 1,000 rows, 200 evidence rows per company, and
  the 60-per-minute client rate.

## Revocation

- Revoking a token in the owner MCP page refuses its next request.
- Turning the flag off refuses every import token.

## Release steps (operator)

1. Merge the exact head and build once.
2. Precisely merge these files into the deployed runtime:
   - `deploy/production/state.py` and `deploy/production/core_entry.py` (flag validation);
   - `deploy/production/mcp/okwhip-mcp-relay` (two client IDs).
3. Set `BILLIONMAIL_OKWHIP_MCP_IMPORT=true` only when the owner wants the clients.
4. In the owner MCP page, issue `codex-import` or `claude-import` for one day.
5. Install a separate authorized-key line fixed to `okwhip-mcp-relay codex-import` (or `claude-import`), and a separate local SSH profile.

Rollback: set the flag to false and restart.

## Verification

Test data is synthetic only.

```sh
cd core
UM_TEST_POSTGRES=true go test ./internal/service/okwhip/agenthttp -run TestImportMCP -count=1 -v
cd frontend && node --test qa/mcp-import.test.mjs
cd ../../mcp && npm test
python3 -m unittest qa/production-profile/test_mcp_import.py
```

Desktop client acceptance and a real customs file are not covered by these tests.
