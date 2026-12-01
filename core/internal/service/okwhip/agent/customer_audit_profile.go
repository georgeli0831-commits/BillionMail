package agent

import (
	"strings"

	"billionmail-core/internal/service/okwhip/authz"
)

// Okwhip modification, 2026-12-01: customer audit MCP profile. A separate
// opt-in purpose like the draft clients: owner-issued, read-only audit scopes
// only, at most one day. The remote read-only and draft profiles are unchanged.
const CustomerAuditValidDays = 1
const CustomerAuditLifetime = int64(CustomerAuditValidDays * 86400)

func CustomerAuditTokenAllowed(client string, scopes []string, createdAt, expiresAt int64) bool {
	return authz.CustomerAuditMCPAvailable() && authz.ValidCustomerAuditProfile(client, scopes) && createdAt > 0 && expiresAt > createdAt && expiresAt-createdAt <= CustomerAuditLifetime
}

// managementProfile names the opt-in purposes that are currently offered,
// in a fixed order: drafts, customer-audit, acquisition, import. The existing names
// are unchanged.
func managementProfile(drafts, audit, acquire, imports bool) string {
	parts := []string{}
	if drafts {
		parts = append(parts, "drafts")
	}
	if audit {
		parts = append(parts, "customer-audit")
	}
	if acquire {
		parts = append(parts, "acquisition")
	}
	if imports {
		parts = append(parts, "import")
	}
	if len(parts) == 0 {
		return RemoteProfile
	}
	return RemoteProfile + "-with-" + strings.Join(parts, "-and-")
}
