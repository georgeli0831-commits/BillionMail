package agent

import "billionmail-core/internal/service/okwhip/authz"

// Search clients cannot acquire legacy tools; legacy clients cannot acquire the
// new capability. Existing tokens and their saved scopes remain unchanged.
func validClientScope(client, scope string) bool {
	if authz.Action(scope) == authz.MailHealthSummary && !authz.MailHealthAvailable() {
		return false
	}
	if authz.IsDraftClient(client) || authz.IsDraftAction(authz.Action(scope)) {
		return authz.DraftAuthoringAvailable() && authz.IsDraftClient(client) && authz.IsDraftAction(authz.Action(scope))
	}
	if authz.IsCustomerAuditClient(client) || authz.IsCustomerAuditAction(authz.Action(scope)) {
		return authz.CustomerAuditMCPAvailable() && authz.IsCustomerAuditClient(client) && authz.IsCustomerAuditAction(authz.Action(scope)) &&
			(!authz.IsCustomerAuditExecAction(authz.Action(scope)) || authz.CustomerAuditExecAvailable())
	}
	if authz.IsAcquisitionClient(client) {
		return authz.AcquisitionMCPAvailable() && authz.IsAcquisitionMCPAction(authz.Action(scope))
	}
	if authz.IsImportClient(client) {
		return authz.ImportMCPAvailable() && authz.IsImportMCPAction(authz.Action(scope))
	}
	// Remote read-only clients may hold only the closed read-only list.
	if IsRemoteClient(client) {
		return IsRemoteReadOnlyAction(authz.Action(scope))
	}
	local := authz.IsLocalSearchAction(authz.Action(scope))
	return local == authz.IsSearchClient(client)
}
