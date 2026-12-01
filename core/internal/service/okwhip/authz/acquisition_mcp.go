package authz

// Okwhip modification, 2026-12-01: controlled acquisition MCP profile.
//
// The production socket offers the 15 remote read-only tools, the three draft
// tools and the customer audit contract. Prospect search (local pool, Brave
// preview), AI screening/research and WhatsApp acquisition snapshots already
// exist as native agent tools, but no production socket client may hold them.
// This profile lets two dedicated clients (codex-acquire / claude-acquire)
// hold a closed list of them, for one day, only while the owner opt-in flag
// is set. Nothing in the list sends, transfers into identities, approves,
// imports or stores provider results: external discovery (which stores
// results), WhatsApp transfer and every identity/draft/task write stay out.
// No existing token gains these scopes and the other profiles are unchanged.

import "os"

const AcquisitionMCPEnv = "BILLIONMAIL_OKWHIP_MCP_ACQUISITION"

// AcquisitionMCPActions is a closed list, not derived from annotations.
func AcquisitionMCPActions() []Action {
	return []Action{
		SourcingStrategiesList, SourcingStrategiesGet,
		SourcingSearchConfigStatus, SourcingSearchPreview,
		SourcingSearchStart, SourcingSearchGet, SourcingSearchResults,
		SourcingAIMetadata, SourcingAIStart, SourcingAIGet, SourcingAIResult, SourcingAICancel,
		WhatsAppAcquisitionStart, WhatsAppAcquisitionGet, WhatsAppAcquisitionResults,
	}
}

func IsAcquisitionMCPAction(action Action) bool {
	for _, known := range AcquisitionMCPActions() {
		if known == action {
			return true
		}
	}
	return false
}

// AcquisitionAIMaxPages caps the pages an acquisition-client AI run may fetch,
// default home/contact/about pages included. It is stored in the run budget.
const AcquisitionAIMaxPages = 10

func IsAcquisitionClient(client string) bool {
	return client == "codex-acquire" || client == "claude-acquire"
}

// AcquisitionMCPAvailable never turns on because a token has a scope.
func AcquisitionMCPAvailable() bool {
	return os.Getenv(AcquisitionMCPEnv) == "true" && Enabled() && os.Getenv("BILLIONMAIL_OKWHIP_U1_ENABLED") == "true" && os.Getenv("BILLIONMAIL_OKWHIP_MCP_ENABLED") == "true"
}

// ValidAcquisitionProfile: a dedicated client holding only listed scopes.
func ValidAcquisitionProfile(client string, scopes []string) bool {
	if !IsAcquisitionClient(client) || len(scopes) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, scope := range scopes {
		if !IsAcquisitionMCPAction(Action(scope)) || seen[scope] {
			return false
		}
		seen[scope] = true
	}
	return true
}

// acquisitionDenied is checked first in Authorize: an acquisition client is
// confined to its list, behind the flag, with a valid profile.
func acquisitionDenied(p Principal, action Action) bool {
	if !IsAcquisitionClient(p.ClientID) {
		return false
	}
	return p.Channel != "mcp" || !AcquisitionMCPAvailable() || !ValidAcquisitionProfile(p.ClientID, p.Scopes) || !IsAcquisitionMCPAction(action)
}
