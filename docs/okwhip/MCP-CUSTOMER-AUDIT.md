# MCP customer data audit (opt-in: read, and execution per Spec D5)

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

## Execution (Spec D5, second opt-in flag)

With `BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT_EXEC=true` (requires the read
flag), seven more scopes exist. Each is one operation; the owner ticks them
one by one (only the read scopes are preselected):

| Scope | Operation | Arguments |
| --- | --- | --- |
| `customer_audit_run_create` | freeze a narrowed run | `kinds`, at least one filter (strategy, batch, status, group, created range, or D4 recorded fields), `idempotency_key` |
| `customer_audit_run_step` | advance the scan one bounded batch | `run_id` |
| `customer_audit_run_cancel` | cancel a scanning run | `run_id` |
| `customer_audit_ai_suggest` | store AI suggestions for ≤10 conflict/review findings | `run_id`, `supplier`, `model`, `limit`, `finding_ids` |
| `customer_audit_decide` | archive / link / dismiss one finding | `finding_id`, `finding_version`, `decision`, `canonical_id`, `archive_ids` (≤50), `idempotency_key` |
| `customer_audit_auto_clean` | logically archive exact duplicates (≤50 per call) | `run_id`, `limit` |
| `customer_audit_undo` | undo an archive or link | `action_id`, `idempotency_key` |

Boundaries, all enforced in Go and covered by synthetic PG tests:

- **Own runs only.** A run created through MCP records `origin_client` and
  `origin_token`. Every other operation (step, cancel, AI, decide, clean, undo)
  resolves the run of its run / finding / action and refuses (403) anything not
  created by the calling token. Console runs are out of reach.
- **Narrow, capped runs.** No full scan; at most 3 runs per token and 5,000
  frozen rows per run (larger is refused and rolled back).
- **Hard budgets MCP cannot change.** MCP runs get an AI budget of 20 calls /
  60,000 tokens; there is no budget tool. At most 200 execution calls per token
  (started or succeeded), then 429. The per-client per-minute limit still applies.
- **Idempotency.** Create, decide and undo need a client key (8–48 chars); it is
  stored as `mcp-` plus a fixed 40-hex digest of token and key (44 characters for any token ID or 8–48 character key), so it never collides with console keys or other
  tokens. Same key + same input replays; same key + different input conflicts.
  Step, cancel and clean are naturally repeatable.
- **Live revocation.** Every write transaction share-locks the issuing owner's
  admin role and the token row (`TokenActorCheck`): a revocation, expiry or
  demotion committed first refuses the write; one started later waits. The AI
  loop re-checks before every paid call.
- **AI decides nothing.** Suggestions are stored on the finding; only
  `customer_audit_decide` / `auto_clean` change state, and only on explicit calls.
- Actions are recorded with the issuing owner as actor, and the MCP call audit
  records client, token and tool. Nothing sends mail or WhatsApp.

The call audit row is completed after the business transaction commits; if
that bookkeeping fails, the action has still happened and the same idempotency
key replays it safely.

Not available through MCP at all: raising AI budgets, model configuration,
deleting records, suppression or consent changes.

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
   only when the owner wants the clients, and additionally
   `BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT_EXEC=true` for execution. Both default
   to absent/false.
4. In the owner MCP page select `codex-audit` / `claude-audit`, tick the read
   scopes and only the execution scopes the task needs, issue for one day, install a separate authorized-key line fixed to
   `okwhip-mcp-relay codex-audit` (or `claude-audit`) and a separate local SSH
   profile. Never reuse a read-only or draft credential.

Rollback: set the flag false and restart; audit tokens fail closed, others are
unaffected.

## Verification

```sh
cd core
UM_TEST_POSTGRES=true go test ./internal/service/okwhip/agenthttp -run CustomerAudit -count=1 -v
BM1_TEST_POSTGRES=true go test ./internal/service/okwhip/customeraudit -run MCPRuns -count=1 -v
cd frontend && node --test qa/mcp-customer-audit.test.mjs
cd ../../mcp && npm test
python3 -m unittest qa/production-profile/test_mcp_customer_audit.py
```

Desktop client acceptance is not covered by these tests.
