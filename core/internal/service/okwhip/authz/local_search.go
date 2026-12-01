package authz

import "os"

const (
	SourcingSearchConfigStatus Action = "sourcing_search_config_status"
	SourcingSearchPreview      Action = "sourcing_search_preview"
)

func LocalSearchAgentActions() []Action {
	return []Action{SourcingSearchConfigStatus, SourcingSearchPreview}
}

func IsLocalSearchAction(action Action) bool {
	return action == SourcingSearchConfigStatus || action == SourcingSearchPreview
}

func IsSearchClient(client string) bool { return client == "codex-search" || client == "claude-search" }

// This capability never enables itself merely because a token has a scope.
func LocalSearchAvailable() bool {
	for _, name := range []string{"BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "BILLIONMAIL_OKWHIP_MCP_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED"} {
		if os.Getenv(name) != "true" {
			return false
		}
	}
	return true
}

// A name was not reserved in earlier versions. Pure legacy scope collections
// remain valid even on a colliding client name; no row/scopes are rewritten.
// Any collection containing a new scope must be exclusively the new profile.
func ValidAgentScopeProfile(client string, scopes []string) bool {
	if IsDraftClient(client) || UsesDraftScopes(scopes) {
		return ValidDraftProfile(client, scopes)
	}
	if IsCustomerAuditClient(client) || UsesCustomerAuditScopes(scopes) {
		return ValidCustomerAuditProfile(client, scopes)
	}
	if IsAcquisitionClient(client) {
		return ValidAcquisitionProfile(client, scopes)
	}
	if IsImportClient(client) {
		return ValidImportProfile(client, scopes)
	}
	if len(scopes) == 0 {
		return false
	}
	local, legacy := false, false
	for _, scope := range scopes {
		action := Action(scope)
		if !IsAgentAction(action) {
			return false
		}
		if IsLocalSearchAction(action) {
			local = true
		} else {
			legacy = true
		}
	}
	return !local || (IsSearchClient(client) && !legacy)
}

func UsesLocalSearchScopes(scopes []string) bool {
	for _, scope := range scopes {
		if IsLocalSearchAction(Action(scope)) {
			return true
		}
	}
	return false
}
