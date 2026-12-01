package agent

import "billionmail-core/internal/service/okwhip/authz"

// Search clients cannot acquire legacy tools; legacy clients cannot acquire the
// new capability. Existing tokens and their saved scopes remain unchanged.
func validClientScope(client, scope string) bool {
	// Remote read-only clients may hold only the closed read-only list.
	if IsRemoteClient(client) {
		return IsRemoteReadOnlyAction(authz.Action(scope))
	}
	local := authz.IsLocalSearchAction(authz.Action(scope))
	return local == authz.IsSearchClient(client)
}
