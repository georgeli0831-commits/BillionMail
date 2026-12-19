package outreachsmtp

import (
	"context"
	"crypto/x509"
	"net"
	"os"
	"strings"
)

// This reviewed identity cannot be overridden by form fields, a spreadsheet,
// or the unrelated HTTPS provider settings.
const (
	AmandaEnabledEnv  = "BILLIONMAIL_OKWHIP_AMANDA_ENABLED"
	AmandaEmail       = "amanda@" + Domain
	AmandaDisplayName = "Amanda | OK Whip"
	AmandaCompany     = "Fangchenggang Huaou Gas Co.,Ltd"
	AmandaPostal      = "No. 251 Xiaolongmen Street, Gongche Town, Gangkou District, Fangchenggang, Guangxi, 538004, China"
)

func AmandaFooter(link string) string {
	return "-- \n" + AmandaCompany + "\n" + AmandaPostal + "\nFood-grade N2O · For culinary use only · 21+\nDo not inhale.\n" + optOutText + link
}

func ValidAmandaRecipient(address string) bool {
	return validRecipient(address) && !strings.EqualFold(address, AmandaEmail)
}

func AmandaEnabled() bool {
	return os.Getenv(AmandaEnabledEnv) == "true" && os.Getenv(AliEnabledEnv) == "true" &&
		os.Getenv(EnabledEnv) != "true" && protected()
}

func SendAmanda(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), msg Message) error {
	return sendAmanda(ctx, dial, msg, nil)
}

func sendAmanda(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), msg Message, roots *x509.CertPool) error {
	if dial == nil || !AmandaEnabled() {
		return ErrDisabled
	}
	if msg.Email != AmandaEmail || msg.Name != "Amanda" || msg.Company != AmandaCompany || msg.PostalAddress != AmandaPostal ||
		ProviderOf(msg.Credential) != ProviderAliyun {
		return ErrIdentity
	}
	if !ValidAmandaRecipient(msg.To) || !referencePattern.MatchString(msg.Reference) {
		return ErrMessage
	}
	return sendEnvelope(ctx, dial, msg, roots, true)
}
