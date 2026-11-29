package authz

import "os"

const (
	WhatsAppAcquisitionStart    Action = "whatsapp_acquisition_start"
	WhatsAppAcquisitionGet      Action = "whatsapp_acquisition_get"
	WhatsAppAcquisitionResults  Action = "whatsapp_acquisition_results"
	WhatsAppAcquisitionTransfer Action = "whatsapp_acquisition_transfer"
)

// Acquiring a review snapshot never grants permission to create a channel
// identity. Transfer is an owner-UI action and is not an agent scope.
func WhatsAppAcquisitionAgentActions() []Action {
	return []Action{WhatsAppAcquisitionStart, WhatsAppAcquisitionGet, WhatsAppAcquisitionResults}
}

func IsWhatsAppAcquisitionAction(action Action) bool {
	if action == WhatsAppAcquisitionTransfer {
		return true
	}
	for _, known := range WhatsAppAcquisitionAgentActions() {
		if known == action {
			return true
		}
	}
	return false
}

func WhatsAppAcquisitionAvailable() bool {
	return WhatsAppAvailable() && os.Getenv("BILLIONMAIL_OKWHIP_W2_ENABLED") == "true"
}
