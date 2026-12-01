package authz

import (
	"context"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

// Okwhip modification, 2026-12-01: delegated owner read.
//
// DelegatedOwnerRead reports whether an MCP principal may read a record that an
// owner created in the UI (original channel ui, no client). It holds only when
// the caller's current token is live, was issued by exactly that owner
// (okwhip_agent_owner_audit action=issue) and the owner is still an active
// admin allowed to issue tokens. Callers use it for read actions only, after
// Authorize has verified the caller's own token and scope; it never covers
// records created by another MCP client, and only the two remote clients may
// use it; local (legacy) clients keep strict client isolation. Any storage
// error refuses.
func DelegatedOwnerRead(ctx context.Context, db gdb.DB, caller, original Principal) bool {
	if db == nil || caller.Channel != "mcp" || !delegatedReadClient(caller.ClientID) || caller.TokenID <= 0 || caller.AccountID <= 0 ||
		original.Channel != "ui" || original.AccountID <= 0 || original.ClientID != "" || original.TokenID != 0 {
		return false
	}
	rows, err := db.GetAll(ctx, `SELECT a.actor_id FROM okwhip_agent_owner_audit a JOIN okwhip_agent_tokens t ON t.id=a.token_id WHERE a.action='issue' AND a.token_id=? AND t.account_id=? AND t.client_id=? AND t.revoked_at=0 AND t.expires_at>?`,
		caller.TokenID, caller.AccountID, caller.ClientID, time.Now().Unix())
	if err != nil || len(rows) != 1 || rows[0]["actor_id"].Int64() != original.AccountID {
		return false
	}
	return Authorize(ctx, db, Principal{Channel: "ui", AccountID: original.AccountID}, AgentTokenIssue) == nil
}

// delegatedReadClient is the closed remote client list (agent.RemoteClients);
// authz cannot import agent.
func delegatedReadClient(client string) bool {
	return client == "claude-remote" || client == "codex-remote"
}
