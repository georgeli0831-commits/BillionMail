package agent

import "billionmail-core/internal/service/okwhip/authz"

const DraftValidDays = 1
const DraftLifetime = int64(DraftValidDays * 86400)
const DraftRemoteProfile = "production-ssh-readonly-with-drafts"

func RemoteManagementProfile() (string, []authz.Action) {
	drafts, audit, acquire, imports := authz.DraftAuthoringAvailable(), authz.CustomerAuditMCPAvailable(), authz.AcquisitionMCPAvailable(), authz.ImportMCPAvailable()
	actions := RemoteAvailableActions()
	if drafts {
		actions = append(actions, authz.DraftAgentActions()...)
	}
	if audit {
		actions = append(actions, authz.CustomerAuditReadActions()...)
		if authz.CustomerAuditExecAvailable() {
			actions = append(actions, authz.CustomerAuditExecActions()...)
		}
	}
	if acquire {
		actions = append(actions, AcquisitionAvailableActions(actions)...)
	}
	if imports {
		actions = append(actions, closedAvailableActions(authz.ImportMCPActions(), actions)...)
	}
	return managementProfile(drafts, audit, acquire, imports), actions
}

// The existing remote-readonly mode stays unchanged. Draft clients are a
// separate opt-in purpose, issued by an owner for at most one day.
func DraftTokenAllowed(client string, scopes []string, createdAt, expiresAt int64) bool {
	return authz.DraftAuthoringAvailable() && authz.ValidDraftProfile(client, scopes) && createdAt > 0 && expiresAt > createdAt && expiresAt-createdAt <= DraftLifetime
}

func IsSocketClient(client string) bool {
	return IsRemoteClient(client) || (authz.DraftAuthoringAvailable() && authz.IsDraftClient(client)) ||
		(authz.CustomerAuditMCPAvailable() && authz.IsCustomerAuditClient(client)) ||
		(authz.AcquisitionMCPAvailable() && authz.IsAcquisitionClient(client)) ||
		(authz.ImportMCPAvailable() && authz.IsImportClient(client))
}

func SocketTokenAllowed(identity Identity) bool {
	if authz.IsDraftClient(identity.ClientID) {
		return DraftTokenAllowed(identity.ClientID, identity.Principal.Scopes, identity.CreatedAt, identity.ExpiresAt)
	}
	if authz.IsCustomerAuditClient(identity.ClientID) {
		return CustomerAuditTokenAllowed(identity.ClientID, identity.Principal.Scopes, identity.CreatedAt, identity.ExpiresAt)
	}
	if authz.IsAcquisitionClient(identity.ClientID) {
		return AcquisitionTokenAllowed(identity.ClientID, identity.Principal.Scopes, identity.CreatedAt, identity.ExpiresAt)
	}
	if authz.IsImportClient(identity.ClientID) {
		return ImportTokenAllowed(identity.ClientID, identity.Principal.Scopes, identity.CreatedAt, identity.ExpiresAt)
	}
	return RemoteTokenAllowed(identity.ClientID, identity.Principal.Scopes, identity.CreatedAt, identity.ExpiresAt)
}
