package sourcing

import "billionmail-core/internal/service/okwhip/channelcontact/syntax"

// Imported sources are declarations tied to an authorized file/row. Validating
// their URL does not claim we fetched it or verified a platform account.
func validateImportChannels(values map[string]string) error {
	for field, sourceField := range map[string]string{"phone": "phone_source_url", "whatsapp_url": "whatsapp_source_url"} {
		value, source := values[field], values[sourceField]
		if source != "" && (value == "" || !sourceURL(source)) {
			return invalid("invalid imported channel source")
		}
		if value == "" {
			continue
		}
		if field == "phone" {
			if _, err := syntax.NormalizePhone(value); err != nil {
				return invalid("invalid imported international phone")
			}
		} else {
			if _, err := syntax.ParseWhatsAppURL(value); err != nil {
				return invalid("invalid imported WhatsApp link")
			}
		}
	}
	return nil
}
