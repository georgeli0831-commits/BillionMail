package agent

import "billionmail-core/internal/service/okwhip/authz"

// Okwhip modification, 2026-12-01: customer audit MCP profile. A separate
// opt-in purpose like the draft clients: owner-issued, read-only audit scopes
// only, at most one day. The remote read-only and draft profiles are unchanged.
const CustomerAuditValidDays = 1
const CustomerAuditLifetime = int64(CustomerAuditValidDays * 86400)

func CustomerAuditTokenAllowed(client string, scopes []string, createdAt, expiresAt int64) bool {
	return authz.CustomerAuditMCPAvailable() && authz.ValidCustomerAuditProfile(client, scopes) && createdAt > 0 && expiresAt > createdAt && expiresAt-createdAt <= CustomerAuditLifetime
}

// managementProfile names the opt-in purposes that are currently offered.
func managementProfile(drafts, audit bool) string {
	switch {
	case drafts && audit:
		return RemoteProfile + "-with-drafts-and-customer-audit"
	case drafts:
		return DraftRemoteProfile
	case audit:
		return RemoteProfile + "-with-customer-audit"
	}
	return RemoteProfile
}
