package agent

import "billionmail-core/internal/service/okwhip/authz"

// Okwhip modification, 2026-12-01: controlled acquisition MCP profile. A
// separate opt-in purpose like the draft and audit clients: owner-issued,
// closed scope list, at most one day. The other profiles are unchanged.
const AcquisitionValidDays = 1
const AcquisitionLifetime = int64(AcquisitionValidDays * 86400)

func AcquisitionTokenAllowed(client string, scopes []string, createdAt, expiresAt int64) bool {
	return authz.AcquisitionMCPAvailable() && authz.ValidAcquisitionProfile(client, scopes) && createdAt > 0 && expiresAt > createdAt && expiresAt-createdAt <= AcquisitionLifetime
}

// AcquisitionAvailableActions is the closed list restricted to modules that
// are enabled, without repeating tools already offered.
func AcquisitionAvailableActions(offered []authz.Action) []authz.Action {
	return closedAvailableActions(authz.AcquisitionMCPActions(), offered)
}

// closedAvailableActions is a closed list restricted to enabled modules,
// without repeating tools already offered.
func closedAvailableActions(list, offered []authz.Action) []authz.Action {
	seen := map[authz.Action]bool{}
	for _, action := range offered {
		seen[action] = true
	}
	available := map[authz.Action]bool{}
	for _, action := range authz.AvailableAgentActions() {
		available[action] = true
	}
	result := []authz.Action{}
	for _, action := range list {
		if available[action] && !seen[action] {
			result = append(result, action)
		}
	}
	return result
}
