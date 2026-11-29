package authz

import "os"

const (
	WhatsAppMetadata          Action = "whatsapp_metadata"
	WhatsAppIdentitiesList    Action = "whatsapp_identities_list"
	WhatsAppIdentitiesGet     Action = "whatsapp_identities_get"
	WhatsAppIdentitiesCreate  Action = "whatsapp_identities_create"
	WhatsAppIdentitiesUpdate  Action = "whatsapp_identities_update"
	WhatsAppIdentitiesConsent Action = "whatsapp_identities_consent"
	WhatsAppIdentitiesBlock   Action = "whatsapp_identities_block"
	WhatsAppNotesAdd          Action = "whatsapp_notes_add"
	WhatsAppDraftsSave        Action = "whatsapp_drafts_save"
	WhatsAppTasksSave         Action = "whatsapp_tasks_save"
	WhatsAppTasksComplete     Action = "whatsapp_tasks_complete"
	WhatsAppTimelineList      Action = "whatsapp_timeline_list"
	WhatsAppDraftsList        Action = "whatsapp_drafts_list"
	WhatsAppTasksList         Action = "whatsapp_tasks_list"
)

// Scope additions require an explicit new token; existing tokens are never upgraded.
// Company reassignment stays UI-only. MCP may record an opt-out, never opt-in.
func WhatsAppAgentActions() []Action {
	return []Action{WhatsAppMetadata, WhatsAppIdentitiesList, WhatsAppIdentitiesGet, WhatsAppIdentitiesCreate,
		WhatsAppIdentitiesConsent, WhatsAppIdentitiesBlock, WhatsAppNotesAdd, WhatsAppDraftsSave,
		WhatsAppTasksSave, WhatsAppTasksComplete, WhatsAppTimelineList, WhatsAppDraftsList, WhatsAppTasksList}
}
func IsWhatsAppAction(action Action) bool {
	if action == WhatsAppIdentitiesUpdate {
		return true
	}
	for _, known := range WhatsAppAgentActions() {
		if action == known {
			return true
		}
	}
	return false
}
func WhatsAppAvailable() bool {
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_W1_ENABLED", "BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		if os.Getenv(flag) != "true" {
			return false
		}
	}
	return true
}
