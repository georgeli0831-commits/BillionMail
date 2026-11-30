package agent

import "billionmail-core/internal/service/okwhip/authz"

// Search clients cannot acquire legacy tools; legacy clients cannot acquire the
// new capability. Existing tokens and their saved scopes remain unchanged.
func validClientScope(client, scope string) bool {
	local := authz.IsLocalSearchAction(authz.Action(scope))
	return local == authz.IsSearchClient(client)
}
