package authz

const (
	SourcingAIStart    Action = "sourcing_ai_start"
	SourcingAIGet      Action = "sourcing_ai_get"
	SourcingAIResult   Action = "sourcing_ai_result"
	SourcingAICancel   Action = "sourcing_ai_cancel"
	SourcingAIMetadata Action = "sourcing_ai_metadata"
)

func AIAgentActions() []Action {
	return []Action{SourcingAIStart, SourcingAIGet, SourcingAIResult, SourcingAICancel, SourcingAIMetadata}
}
func IsAIAction(action Action) bool {
	for _, known := range AIAgentActions() {
		if known == action {
			return true
		}
	}
	return false
}
