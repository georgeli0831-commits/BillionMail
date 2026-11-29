package sourcingai

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/channelcontact"
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"net/url"
	"os"
)

const targetWhatsApp = "whatsapp"

func focusedEnabled() bool {
	return os.Getenv("BILLIONMAIL_OKWHIP_W2_ENABLED") == "true" && os.Getenv("BILLIONMAIL_OKWHIP_W1_ENABLED") == "true"
}

func (s *Store) authorizeTarget(ctx context.Context, p authz.Principal, action authz.Action, target string) error {
	if err := s.authorizeRun(ctx, p, action); err != nil {
		return err
	}
	if target == "" {
		return nil
	}
	if target != targetWhatsApp {
		return ErrInvalid
	}
	if !focusedEnabled() {
		return ErrDisabled
	}
	additional := authz.WhatsAppAcquisitionStart
	if action == actionGet {
		additional = authz.WhatsAppAcquisitionGet
	}
	if action == actionResult {
		additional = authz.WhatsAppAcquisitionResults
	}
	return s.authorize(ctx, p, additional)
}

func targetFilled(detail sourcing.CompanyDetail, field string) bool {
	if field != "phone" && field != "whatsapp_url" {
		return filled(detail, field)
	}
	for _, contact := range channelcontact.Extract(detail).Contacts {
		if contact.Kind == field || field == "phone" && contact.Kind == "whatsapp_url" {
			return true
		}
	}
	return false
}

func filledForTarget(detail sourcing.CompanyDetail, field, target string) bool {
	if target == targetWhatsApp {
		return targetFilled(detail, field)
	}
	return filled(detail, field)
}

func contactCompanySite(raw, domain string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.User == nil && u.Opaque == "" && u.Fragment == "" && (u.Port() == "" || u.Port() == "443") && companySite(raw, domain)
}

func validContactValue(field, value string) bool {
	if field == "phone" {
		_, err := channelcontact.NormalizePhone(value)
		return err == nil
	}
	if field == "whatsapp_url" {
		_, err := channelcontact.ParseWhatsAppURL(value)
		return err == nil
	}
	return false
}
