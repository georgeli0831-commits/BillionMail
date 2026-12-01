package agent

import "billionmail-core/internal/service/okwhip/authz"

// Okwhip modification, 2026-12-01: controlled import and classification MCP
// profile: owner-issued, closed scope list, at most one day.
const ImportValidDays = 1
const ImportLifetime = int64(ImportValidDays * 86400)

func ImportTokenAllowed(client string, scopes []string, createdAt, expiresAt int64) bool {
	return authz.ImportMCPAvailable() && authz.ValidImportProfile(client, scopes) && createdAt > 0 && expiresAt > createdAt && expiresAt-createdAt <= ImportLifetime
}
