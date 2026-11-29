# UM identity, action policy and audit

These services implement the identity/storage portion of [UM-PLAN](UM-PLAN.md).
They do not configure desktop clients or establish actual client takeover.

## Configuration and initialization

Only literal `BILLIONMAIL_OKWHIP_MCP_ENABLED=true` enables the services. It
requires U1 and BM4; service entry points independently refuse mismatched flags.
The `zz_okwhip_agent.go` handler registers after original RBAC initialization,
so a fresh database has its original role tables first. A runtime registration
test verifies that order. Migration failure stops the initialization chain and
rolls back its new schema/role metadata.

Startup creates four `okwhip_agent_` tables plus the `agent` role and the exact
known tool permission records (five base UM tools plus thirteen U3 preparation
tools). It never creates accounts, bindings or tokens. U3 actions require their
own feature flag as well as U1/BM4; they are unavailable when U3 is off.

## Owner-issued tokens

Only a trusted UI principal with a currently active administrator account and
role can issue, list or revoke tokens. These new actions never inherit the
BM4-off legacy UI bypass. The services also require explicit confirmation and
an idempotency key for issuance and revocation.

Each explicit issuance creates a new restricted agent account and one role
binding, without changing existing accounts. Its password is an invalid bcrypt
value, so the existing console password verifier cannot log it in. A token has
256 random bits, a `bmcp_` prefix and SHA-256 verifier storage only. No raw token
or token fragment is used as a database value. A client slug contains up to 32
lowercase letters, digits, underscores or hyphens and starts with a letter.

The owner explicitly chooses a nonempty subset of the currently available tool
scopes; the issuance form starts with none selected. Existing tokens never gain
new scopes when U3 is enabled. Default validity
is 30 days, with a 1–90 day bound. One unrevoked token is permitted per client;
even an expired token must be explicitly revoked before replacement. Replacing
a token creates a distinct account; old identity metadata remains for audit.

The raw token appears only in the successful first issuance response. A retry
with the same owner/key/input returns its metadata with `created=false` and
omits the raw token. It cannot recover a lost first response: revoke it and
explicitly issue a replacement. Concurrent identical intents produce one token,
one account and one owner audit; only one response contains the secret.

List returns at most 200 metadata records, active first, without verifier or
raw token. `last_used_at` is the most recent successfully completed audited
business call; it is historical evidence, not an online-status check. Revocation
is immediately checked on later authentication and action authorization.

Agent identities are rows in the original `account` table and can therefore
appear in its account-management list. Do not set their passwords or edit their
roles in that list. Manage MCP credential revocation through the MCP connection
page; role/account rows are retained for audit. The page displays expiry as
“有效期至”. The 30-day default and 90-day maximum are not automatic renewal:
after expiry, the owner must explicitly revoke and issue a replacement.

## Shared action authorization

`authz.Principal` is constructed only from trusted UI login context or the Go
token authenticator. It must never be decoded from business JSON. All unknown
actions are denied. UI administrator/readonly behavior follows BM4; the original
UI path retains its prior behavior while BM4 is off. New token-management
actions always require MCP/U1/BM4 enabled and an active UI administrator.

An MCP principal must have an unexpired/unrevoked token, active account, active
`agent` role, the action in its token scope and an action in the exact known-tool
allowlist. Authentication and actions query current storage; neither JWT claims,
clientInfo, role caches nor an additional admin role expand MCP permission.
The application service sets trusted channel/client provenance. No token,
owner settings, sending, approval, list/remove suppression or deletion tool exists.
U3 adds versioned strategies, candidates, evidence, sourced contacts and bounded
`mcp_rows` import preview/commit. File upload and owner approval are not MCP tools.
Both UI and MCP call `sourcingconsole.Execute` and the same sourcing store;
mutation audit completion is part of its transaction, including replay. See
[U3 implementation contract](U3-PLAN.md). Historical UM validation reports describe
the original five-tool baseline; they do not prove actual desktop acceptance.

## Durable call records and limits

Each authenticated business attempt first reserves a PG call row with client,
token reference, exact tool, SHA-256 input hash and timestamps. Unknown tool
names are stored as fixed `unknown`; their untrusted strings are not retained.
Scope/role refusals are recorded as `denied`. Unverified bearer failures are a
separate transport-level concern, not a verified-client call record.

The PG quota is 60 requests per client per fixed UTC minute, shared across
transport/store instances and token replacements. Over-limit calls record
`rate_limited`, return safe code `RATE_LIMITED` and HTTP 429, and do not raise
the counter past 60. Quota and reservation share a transaction; failed audit
storage also rolls back the quota write. There is no memory-only fallback.

`FinishTx` runs in the suppression mutation transaction through `AfterTx`, on
fresh writes and idempotent replays. Missing audit storage or a rejected COMMIT
rolls back business changes and successful call completion together. Read tools
must complete their audit before returning data. Safe failure recording changes
only `started` rows and cannot overwrite an already committed success.

Result references are restricted identifiers/hashes, not full responses or
email addresses. Error output uses fixed safe codes; raw SQL causes, bearer
credentials and request/response bodies are not recorded in these tables.

Denied and rate-limited verified-client attempts also create audit rows, so
the call table can keep growing during sustained refusals. There is no automatic
retention or archive job in UM. Before production use, monitor row/storage growth
and design an explicit archive/retention policy that preserves required audit
and idempotency evidence. No such production policy was deployed by this work.

## Verification scope

Isolated PG tests use original RBAC table definitions. They cover policy/role
matrices, live scope/expiry/revocation, owner confirmation, hash-only metadata,
concurrent issuance, audit rollback, startup order/idempotency, 80 concurrent
requests with exactly 60 accepted and 20 rate-limited, unknown-tool auditing and
an actual deferred constraint failure at COMMIT. They do not prove a real
Codex or Claude desktop configuration. The root integration records final build,
transport/client verification, review and release evidence separately.
