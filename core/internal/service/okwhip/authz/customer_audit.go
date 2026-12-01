package authz

// Okwhip modification, 2026-12-01: customer audit MCP contract.
//
// The customer data audit has its own MCP contract, separate from the 15
// remote read-only tools and the three draft tools: four read tools, and
// (behind a second opt-in flag) seven execution scopes, each explicit. Only the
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

	// Execution (Spec D5): each operation is its own explicit scope.
	CustomerAuditRunCreate Action = "customer_audit_run_create"
	CustomerAuditRunStep   Action = "customer_audit_run_step"
	CustomerAuditRunCancel Action = "customer_audit_run_cancel"
	CustomerAuditAISuggest Action = "customer_audit_ai_suggest"
	CustomerAuditDecide    Action = "customer_audit_decide"
	CustomerAuditAutoClean Action = "customer_audit_auto_clean"
	CustomerAuditUndo      Action = "customer_audit_undo"
	CustomerAuditExecEnv          = "BILLIONMAIL_OKWHIP_MCP_CUSTOMER_AUDIT_EXEC"
)

func CustomerAuditExecActions() []Action {
	return []Action{CustomerAuditRunCreate, CustomerAuditRunStep, CustomerAuditRunCancel, CustomerAuditAISuggest, CustomerAuditDecide, CustomerAuditAutoClean, CustomerAuditUndo}
}

func IsCustomerAuditExecAction(a Action) bool {
	for _, known := range CustomerAuditExecActions() {
		if a == known {
			return true
		}
	}
	return false
}

// CustomerAuditExecAvailable needs the read contract plus its own opt-in.
func CustomerAuditExecAvailable() bool {
	return CustomerAuditMCPAvailable() && os.Getenv(CustomerAuditExecEnv) == "true"
}

// CustomerAuditReadActions are the four read-only tools.
func CustomerAuditReadActions() []Action {
	return []Action{CustomerAuditOverview, CustomerAuditRuns, CustomerAuditRunGet, CustomerAuditFindings}
}

func CustomerAuditAgentActions() []Action {
	return append(CustomerAuditReadActions(), CustomerAuditExecActions()...)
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

// CustomerAuditIssuer returns the single owner who issued the caller's live
// token while that owner is still an active administrator. Execution acts as
// that owner, so the audit tables keep the real administrator as actor.
func CustomerAuditIssuer(ctx context.Context, db gdb.DB, caller Principal) (int64, bool) {
	if db == nil || caller.Channel != "mcp" || !IsCustomerAuditClient(caller.ClientID) || caller.TokenID <= 0 || caller.AccountID <= 0 {
		return 0, false
	}
	rows, err := db.GetAll(ctx, `SELECT a.actor_id FROM okwhip_agent_owner_audit a JOIN okwhip_agent_tokens t ON t.id=a.token_id WHERE a.action='issue' AND a.token_id=? AND t.account_id=? AND t.client_id=? AND t.revoked_at=0 AND t.expires_at>?`,
		caller.TokenID, caller.AccountID, caller.ClientID, time.Now().Unix())
	if err != nil || len(rows) != 1 || rows[0]["actor_id"].Int64() <= 0 {
		return 0, false
	}
	roles, err := ActiveRoles(ctx, db, rows[0]["actor_id"].Int64())
	if err != nil || !HasRole(roles, "admin") {
		return 0, false
	}
	return rows[0]["actor_id"].Int64(), true
}

// CustomerAuditIssuerIsAdmin holds when the caller's live token was issued by
// exactly one owner who is still an active administrator. The audit data is
// administrator-only in the UI, so a token outlives neither its issuer's
// admin role nor the account. Any storage error refuses.
func CustomerAuditIssuerIsAdmin(ctx context.Context, db gdb.DB, caller Principal) bool {
	_, ok := CustomerAuditIssuer(ctx, db, caller)
	return ok
}
