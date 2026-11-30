package authz

const (
	SourcingSearchStart          Action = "sourcing_search_start"
	SourcingSearchGet            Action = "sourcing_search_get"
	SourcingSearchResults        Action = "sourcing_search_results"
	SourcingSearchProviderStatus Action = "sourcing_search_provider_status"
	SourcingSearchDiscover       Action = "sourcing_search_discover"
	SourcingSearchDiscoveryGet   Action = "sourcing_search_discovery_get"
)

func SearchAgentActions() []Action {
	return []Action{SourcingSearchStart, SourcingSearchGet, SourcingSearchResults, SourcingSearchProviderStatus, SourcingSearchDiscover, SourcingSearchDiscoveryGet}
}
func IsSearchAction(action Action) bool {
	for _, known := range append(SearchAgentActions(), LocalSearchAgentActions()...) {
		if known == action {
			return true
		}
	}
	return false
}
