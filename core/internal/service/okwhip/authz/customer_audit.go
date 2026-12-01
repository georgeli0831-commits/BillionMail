package authz

// Okwhip modification, 2026-12-01: customer audit MCP contract.
//
// The customer data audit has its own MCP contract, separate from the 15
// remote read-only tools and the three draft tools. It is read-only: run
// overview, run list, one run and its findings. Creating runs, decisions,
// automatic cleaning, undo and AI suggestions stay in the owner UI. Only the
// dedicated codex-audit / claude-audit clients may hold these scopes, only
// these scopes, for at most one day, and only while the owner opt-in flag is
// set. No existing token gains them.

import (
	"context"
	"os"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

const (
	CustomerAuditOverview Action = "customer_audit_overview"
	CustomerAuditRuns     Action = "customer_audit_runs_list"
	CustomerAuditRunGet   Action = "customer_audit_run_get"
	CustomerAuditFindings Action = "customer_audit_findings_list"
	CustomerAuditMCPEnv          = "BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT"
)

func CustomerAuditAgentActions() []Action {
	return []Action{CustomerAuditOverview, CustomerAuditRuns, CustomerAuditRunGet, CustomerAuditFindings}
}

func IsCustomerAuditAction(a Action) bool {
	for _, known := range CustomerAuditAgentActions() {
		if a == known {
			return true
		}
	}
	return false
}

func IsCustomerAuditClient(client string) bool {
	return client == "codex-audit" || client == "claude-audit"
}

// CustomerAuditMCPAvailable never turns on because a token has a scope.
func CustomerAuditMCPAvailable() bool {
	return os.Getenv(CustomerAuditMCPEnv) == "true" && Enabled() && os.Getenv("BILLIONMAIL_OKWHIP_U1_ENABLED") == "true" && os.Getenv("BILLIONMAIL_OKWHIP_MCP_ENABLED") == "true"
}

func UsesCustomerAuditScopes(scopes []string) bool {
	for _, scope := range scopes {
		if IsCustomerAuditAction(Action(scope)) {
			return true
		}
	}
	return false
}

// ValidCustomerAuditProfile: a dedicated client holding only audit scopes.
func ValidCustomerAuditProfile(client string, scopes []string) bool {
	if !IsCustomerAuditClient(client) || len(scopes) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, scope := range scopes {
		if !IsCustomerAuditAction(Action(scope)) || seen[scope] {
			return false
		}
		seen[scope] = true
	}
	return true
}

// CustomerAuditIssuerIsAdmin holds when the caller's live token was issued by
// exactly one owner who is still an active administrator. The audit data is
// administrator-only in the UI, so a token outlives neither its issuer's
// admin role nor the account. Any storage error refuses.
func CustomerAuditIssuerIsAdmin(ctx context.Context, db gdb.DB, caller Principal) bool {
	if db == nil || caller.Channel != "mcp" || !IsCustomerAuditClient(caller.ClientID) || caller.TokenID <= 0 || caller.AccountID <= 0 {
		return false
	}
	rows, err := db.GetAll(ctx, `SELECT a.actor_id FROM okwhip_agent_owner_audit a JOIN okwhip_agent_tokens t ON t.id=a.token_id WHERE a.action='issue' AND a.token_id=? AND t.account_id=? AND t.client_id=? AND t.revoked_at=0 AND t.expires_at>?`,
		caller.TokenID, caller.AccountID, caller.ClientID, time.Now().Unix())
	if err != nil || len(rows) != 1 || rows[0]["actor_id"].Int64() <= 0 {
		return false
	}
	roles, err := ActiveRoles(ctx, db, rows[0]["actor_id"].Int64())
	return err == nil && HasRole(roles, "admin")
}
