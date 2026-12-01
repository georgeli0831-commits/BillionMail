package agent

import "billionmail-core/internal/service/okwhip/authz"

const DraftValidDays = 1
const DraftLifetime = int64(DraftValidDays * 86400)
const DraftRemoteProfile = "production-ssh-readonly-with-drafts"

func RemoteManagementProfile() (string, []authz.Action) {
	if authz.DraftAuthoringAvailable() {
		return DraftRemoteProfile, append(RemoteAvailableActions(), authz.DraftAgentActions()...)
	}
	return RemoteProfile, RemoteAvailableActions()
}

// The existing remote-readonly mode stays unchanged. Draft clients are a
// separate opt-in purpose, issued by an owner for at most one day.
func DraftTokenAllowed(client string, scopes []string, createdAt, expiresAt int64) bool {
	return authz.DraftAuthoringAvailable() && authz.ValidDraftProfile(client, scopes) && createdAt > 0 && expiresAt > createdAt && expiresAt-createdAt <= DraftLifetime
}

func IsSocketClient(client string) bool {
	return IsRemoteClient(client) || (authz.DraftAuthoringAvailable() && authz.IsDraftClient(client))
}

func SocketTokenAllowed(identity Identity) bool {
	if authz.IsDraftClient(identity.ClientID) {
		return DraftTokenAllowed(identity.ClientID, identity.Principal.Scopes, identity.CreatedAt, identity.ExpiresAt)
	}
	return RemoteTokenAllowed(identity.ClientID, identity.Principal.Scopes, identity.CreatedAt, identity.ExpiresAt)
}
