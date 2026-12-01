package authz

// Okwhip modification, 2026-12-01: controlled import and classification MCP
// profile.
//
// Customs/row import and batch classification already exist as native agent
// tools, but no production socket client may hold them. This profile lets
// two dedicated clients (codex-import / claude-import) hold a closed list,
// for one day, only while the owner opt-in flag is set:
//   - read strategies, batches, batch companies and companies;
//   - preview and atomically commit parsed rows (native: mcp_rows source,
//     at most 1000 rows, source evidence kept, duplicates only suggested,
//     never approved);
//   - add classification evidence (type, industry, products, HS codes) as a
//     new evidence row. Company fields are never overwritten; a conflicting
//     fact surfaces in the customer audit for manual review.
// Out: company create/update/exclude/approve, contacts, the customs default
// strategy (owner UI), label taxonomy writes (UI only), suppression, and
// every send. No existing token gains these scopes.

import "os"

const ImportMCPEnv = "BILLIONMAIL_OKWHIP_MCP_IMPORT"

func ImportMCPActions() []Action {
	return []Action{
		SourcingStrategiesList, SourcingStrategiesGet,
		SourcingBatchesList, SourcingBatchCompanies,
		SourcingCompaniesList, SourcingCompaniesGet,
		SourcingImportPreview, SourcingImportCommit,
		SourcingEvidenceAdd,
	}
}

func IsImportMCPAction(action Action) bool {
	for _, known := range ImportMCPActions() {
		if known == action {
			return true
		}
	}
	return false
}

func IsImportClient(client string) bool { return client == "codex-import" || client == "claude-import" }

// ImportMCPAvailable never turns on because a token has a scope.
func ImportMCPAvailable() bool {
	return os.Getenv(ImportMCPEnv) == "true" && Enabled() && os.Getenv("BILLIONMAIL_OKWHIP_U1_ENABLED") == "true" && os.Getenv("BILLIONMAIL_OKWHIP_MCP_ENABLED") == "true"
}

func ValidImportProfile(client string, scopes []string) bool {
	if !IsImportClient(client) || len(scopes) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, scope := range scopes {
		if !IsImportMCPAction(Action(scope)) || seen[scope] {
			return false
		}
		seen[scope] = true
	}
	return true
}

func importDenied(p Principal, action Action) bool {
	if !IsImportClient(p.ClientID) {
		return false
	}
	return p.Channel != "mcp" || !ImportMCPAvailable() || !ValidImportProfile(p.ClientID, p.Scopes) || !IsImportMCPAction(action)
}
