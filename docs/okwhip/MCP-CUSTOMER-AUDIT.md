# MCP customer data audit (read-only, opt-in)

A separate MCP contract for the customer data audit module (`customeraudit`).
It does not extend the 15 remote read-only tools or the three draft tools, and
no existing token gains its scopes.

## Contract

| Tool | Arguments | Returns |
| --- | --- | --- |
| `customer_audit_overview` | none | policy version, live size and archived count per kind, last 10 runs, scope note. No AI model list. |
| `customer_audit_runs_list` | `limit` 1–50 (default 20) | recent runs with progress, snapshot, drift and AI budget |
| `customer_audit_run_get` | `run_id` | one run |
| `customer_audit_findings_list` | `run_id`, optional `class` (exact/conflict/review/quality), `status`, `kind`, `page` 1–10000, `size` 1–50 | findings with member summaries, import sources and stored AI suggestions |

All four are `readOnlyHint=true`, `destructiveHint=false`, `openWorldHint=false`.
Arguments are closed (`additionalProperties:false`); unknown keys are refused.

Not in the contract, by design: creating or cancelling runs, archive / link /
dismiss decisions, automatic cleaning, undo, AI suggestions and AI budget
changes. Those stay in the owner console, which re-checks a live
administrator inside every write transaction. Nothing here sends mail or
WhatsApp, calls a provider or writes business rows; each call writes only the
standard MCP call audit row.

## Who can hold it

- Clients: `codex-audit` and `claude-audit` only. They hold only these four
  scopes; any mix with read-only, draft, search or legacy scopes is refused at
  issue and again at use.
- Lifetime: exactly one day (`CustomerAuditValidDays`). A stored row longer than
  one day is refused at use.
- Issuer: every call also requires that the token's single `issue` owner-audit
  record names an account that is still an active administrator. Removing the
  issuer's admin role cuts the token off at the next call.
- The owner opt-in flag `BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT=true` is required
  (with MCP, U1 and BM4). Without it the tools are not in the catalog, cannot be
  issued and existing audit tokens are refused.

The management profile becomes `production-ssh-readonly-with-customer-audit`
(or `production-ssh-readonly-with-drafts-and-customer-audit` when drafts are
also on). The original `production-ssh-readonly` profile is unchanged when the
flag is off.

## Release steps (operator)

1. Merge the exact head; build the amd64 image once.
2. Precisely merge `deploy/production/state.py`, `deploy/production/core_entry.py`
   (flag validation) and `deploy/production/mcp/okwhip-mcp-relay` (two client
   IDs) into the deployed runtime. Do not replace the runtime directory.
3. Set `BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT=true` in the private runtime env
   only when the owner wants the clients. Default is absent/false.
4. In the owner MCP page select `codex-audit` / `claude-audit`, issue the four
   scopes for one day, install a separate authorized-key line fixed to
   `okwhip-mcp-relay codex-audit` (or `claude-audit`) and a separate local SSH
   profile. Never reuse a read-only or draft credential.

Rollback: set the flag false and restart; audit tokens fail closed, others are
unaffected.

## Verification

```sh
cd core
UM_TEST_POSTGRES=true go test ./internal/service/okwhip/agenthttp -run CustomerAudit -count=1 -v
cd frontend && node --test qa/mcp-customer-audit.test.mjs
cd ../../mcp && npm test
python3 -m unittest qa/production-profile/test_mcp_customer_audit.py
```

Desktop client acceptance is not covered by these tests.
