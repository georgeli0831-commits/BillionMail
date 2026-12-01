package authz

import "os"

const (
	EmailDraftCreate  Action = "email_draft_create"
	EmailDraftGet     Action = "email_draft_get"
	EmailDraftUpdate  Action = "email_draft_update"
	DraftAuthoringEnv        = "BILLIONMAIL_OKWHIP_MCP_DRAFT_AUTHORING"
)

func DraftAgentActions() []Action { return []Action{EmailDraftCreate, EmailDraftGet, EmailDraftUpdate} }
func IsDraftAction(a Action) bool {
	return a == EmailDraftCreate || a == EmailDraftGet || a == EmailDraftUpdate
}
func IsDraftClient(client string) bool { return client == "codex-drafts" || client == "claude-drafts" }
func DraftAuthoringAvailable() bool {
	return os.Getenv(DraftAuthoringEnv) == "true" && Enabled() && os.Getenv("BILLIONMAIL_OKWHIP_U1_ENABLED") == "true" && os.Getenv("BILLIONMAIL_OKWHIP_MCP_ENABLED") == "true"
}
func UsesDraftScopes(scopes []string) bool {
	for _, scope := range scopes {
		if IsDraftAction(Action(scope)) {
			return true
		}
	}
	return false
}

// Dedicated clients cannot mix draft authoring with contact/configuration,
// delivery or paid provider scopes. No existing token gains these scopes.
func ValidDraftProfile(client string, scopes []string) bool {
	if !IsDraftClient(client) || len(scopes) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, scope := range scopes {
		if !IsDraftAction(Action(scope)) || seen[scope] {
			return false
		}
		seen[scope] = true
	}
	return true
}
