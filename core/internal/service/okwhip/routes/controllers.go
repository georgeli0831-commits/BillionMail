// Okwhip modification, 2026-11-28: one production API binding inventory.
package routes

import (
	"billionmail-core/internal/controller/abnormal_recipient"
	"billionmail-core/internal/controller/askai"
	"billionmail-core/internal/controller/batch_mail"
	"billionmail-core/internal/controller/contact"
	"billionmail-core/internal/controller/dockerapi"
	"billionmail-core/internal/controller/domains"
	"billionmail-core/internal/controller/email_template"
	"billionmail-core/internal/controller/files"
	"billionmail-core/internal/controller/languages"
	"billionmail-core/internal/controller/mail_boxes"
	"billionmail-core/internal/controller/mail_services"
	okwhipController "billionmail-core/internal/controller/okwhip"
	"billionmail-core/internal/controller/okwhip_acquisition"
	"billionmail-core/internal/controller/okwhip_agent"
	"billionmail-core/internal/controller/okwhip_ai"
	"billionmail-core/internal/controller/okwhip_auth"
	"billionmail-core/internal/controller/okwhip_customer_audit"
	"billionmail-core/internal/controller/okwhip_mail_provider"
	"billionmail-core/internal/controller/okwhip_search"
	"billionmail-core/internal/controller/okwhip_sourcing"
	"billionmail-core/internal/controller/okwhip_suppression"
	"billionmail-core/internal/controller/okwhip_unsubscribe"
	"billionmail-core/internal/controller/okwhip_whatsapp"
	"billionmail-core/internal/controller/okwhip_whatsapp_cloud"
	"billionmail-core/internal/controller/operation_log"
	"billionmail-core/internal/controller/overview"
	"billionmail-core/internal/controller/rbac"
	"billionmail-core/internal/controller/relay"
	"billionmail-core/internal/controller/settings"
	"billionmail-core/internal/controller/subscribe_list"
	"billionmail-core/internal/controller/tags"
	"billionmail-core/internal/service/okwhip"
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingai"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"billionmail-core/internal/service/okwhip/suppression"
)

func Controllers() []interface{} {
	controllers := []interface{}{okwhip_unsubscribe.NewV1(), rbac.NewV1(), domains.NewV1(), mail_boxes.NewV1(), overview.NewV1(), dockerapi.NewV1(), contact.NewV1(), email_template.NewV1(), batch_mail.NewV1(), files.NewV1(), abnormal_recipient.NewV1(), languages.NewV1(), mail_services.NewV1(), relay.NewV1(), settings.NewV1(), subscribe_list.NewV1(), operation_log.NewV1(), askai.NewV1(), tags.NewV1(), okwhip_auth.NewV1(), okwhip_mail_provider.NewV1(), okwhip_customer_audit.NewV1()}
	if okwhip.Enabled() {
		controllers = append(controllers, okwhipController.NewV1())
	}
	if suppression.Enabled() {
		controllers = append(controllers, okwhip_suppression.NewV1())
	}
	if agent.Enabled() {
		controllers = append(controllers, okwhip_agent.NewV1())
	}
	if sourcing.Enabled() {
		controllers = append(controllers, okwhip_sourcing.NewV1())
	}
	if sourcingsearch.Enabled() {
		controllers = append(controllers, okwhip_search.NewV1())
	}
	if sourcingai.Enabled() {
		controllers = append(controllers, okwhip_ai.NewV1())
	}
	if authz.WhatsAppAvailable() {
		controllers = append(controllers, okwhip_whatsapp.NewV1())
		// Okwhip modification, 2026-12-01: official Cloud API on top of W1.
		controllers = append(controllers, okwhip_whatsapp_cloud.NewV1())
	}
	if authz.WhatsAppAcquisitionAvailable() {
		controllers = append(controllers, okwhip_acquisition.NewV1())
	}
	return controllers
}
