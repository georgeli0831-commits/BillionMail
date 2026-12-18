package agent

import (
	"os"

	"billionmail-core/internal/service/okwhip/authz"
)

// Okwhip modification, 2026-12-01: remote read-only MCP profile.
//
// Two desktop clients reach the agent API through the production tunnel.
// Their tokens are issued only for these client IDs, only for read-only
// tools and only for exactly seven days. The remote gate re-checks all three
// on every request, so a token issued before this profile (or for another
// client) never becomes remotely usable.

const (
	RemoteModeEnv   = "BILLIONMAIL_OKWHIP_MCP_MODE"
	RemoteMode      = "remote-readonly"
	RemoteValidDays = 7
	RemoteLifetime  = int64(RemoteValidDays * 86400)
)

const RemoteProfile = "production-ssh-readonly"

func RemoteEnabled() bool { return Enabled() && os.Getenv(RemoteModeEnv) == RemoteMode }

// ProductionRemote is the deployed SSH read-only profile: only remote clients
// can be issued and only the read-only list is offered.
func ProductionRemote() bool {
	return RemoteEnabled() && os.Getenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE") == "production-v1"
}

// RemoteAvailableActions is the read-only list restricted to the capabilities
// that are currently enabled, in the closed list's order.
func RemoteAvailableActions() []authz.Action {
	available := map[authz.Action]bool{}
	for _, action := range authz.AvailableAgentActions() {
		available[action] = true
	}
	result := []authz.Action{}
	for _, action := range RemoteReadOnlyActions() {
		if available[action] {
			result = append(result, action)
		}
	}
	return result
}

func RemoteClients() []string { return []string{"claude-remote", "codex-remote"} }

func IsRemoteClient(client string) bool { return client == "claude-remote" || client == "codex-remote" }

// RemoteReadOnlyActions is a closed list, not derived from annotations, so a
// future tool is never remotely readable without an explicit review. Every
// entry is advertised with readOnlyHint=true and openWorldHint=false and
// neither writes business rows nor calls an external provider. WhatsApp
// contact reads stay out of v1.
func RemoteReadOnlyActions() []authz.Action {
	return []authz.Action{
		authz.SuppressionCheck, authz.TaskOverview, authz.APIOverviewStats, authz.TaskSendCountSummary, authz.MailHealthSummary,
		authz.SourcingStrategiesList, authz.SourcingStrategiesGet, authz.SourcingCompaniesList, authz.SourcingCompaniesGet,
		authz.SourcingSearchGet, authz.SourcingSearchResults, authz.SourcingSearchProviderStatus, authz.SourcingSearchDiscoveryGet,
		authz.SourcingAIGet, authz.SourcingAIResult, authz.SourcingAIMetadata,
	}
}

func IsRemoteReadOnlyAction(action authz.Action) bool {
	for _, known := range RemoteReadOnlyActions() {
		if known == action {
			return true
		}
	}
	return false
}

// RemoteTokenAllowed is the profile check shared by issuance tests and the
// remote gate: remote client, only read-only scopes, lifetime at most 7 days.
func RemoteTokenAllowed(client string, scopes []string, createdAt, expiresAt int64) bool {
	if !IsRemoteClient(client) || len(scopes) == 0 || createdAt <= 0 || expiresAt <= createdAt || expiresAt-createdAt > RemoteLifetime {
		return false
	}
	for _, scope := range scopes {
		if !IsRemoteReadOnlyAction(authz.Action(scope)) {
			return false
		}
	}
	return true
}
