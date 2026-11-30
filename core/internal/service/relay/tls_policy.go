package relay

import (
	"billionmail-core/internal/model/entity"
	"billionmail-core/internal/service/mail_service"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
)

var relayDNSName = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)

// ValidateRelayTLSSettings rejects values that could change generated Postfix
// syntax. DNS peer identities are supported; IP relay verification is not yet
// accepted by the Postfix policy and must not silently weaken Go verification.
func ValidateRelayTLSSettings(host, port, user, method, helo string, skip int) error {
	if len(host) > 253 || net.ParseIP(host) != nil || !relayDNSName.MatchString(host) {
		return errors.New("SMTP relay requires a DNS hostname, without a URL, port or whitespace")
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 || strconv.Itoa(p) != port {
		return errors.New("invalid SMTP relay port")
	}
	if skip != 0 {
		return errors.New("SMTP certificate verification cannot be skipped")
	}
	if strings.ContainsAny(user, "\r\n\x00\t :") {
		return errors.New("invalid SMTP authentication username")
	}
	if helo != "" && (len(helo) > 253 || !relayDNSName.MatchString(helo)) {
		return errors.New("invalid SMTP HELO hostname")
	}
	if _, err := mail_service.SMTPAuthMethod(method, user); err != nil {
		return err
	}
	return nil
}

func relayTransportParameters(config *entity.BmRelayConfig) ([]string, error) {
	// Old stored skip flags are never honored: every regenerated service verifies
	// identity. New/edited API requests reject the flag and clear legacy values.
	if err := ValidateRelayTLSSettings(config.RelayHost, config.RelayPort, config.AuthUser, config.AuthMethod, config.HeloName, 0); err != nil {
		return nil, err
	}
	caFile, err := mail_service.SMTPTrustFile()
	if err != nil {
		return nil, err
	}
	if _, err := mail_service.VerifiedSMTPTLSConfig(config.RelayHost); err != nil {
		return nil, err
	}
	params := []string{
		"-o smtp_tls_security_level=secure", "-o smtp_tls_secure_cert_match=nexthop",
		"-o smtp_tls_mandatory_protocols=>=TLSv1.2", "-o smtp_tls_CAfile=" + caFile,
		"-o smtp_tls_CApath=/etc/ssl/certs", "-o smtp_tls_servername=" + config.RelayHost,
	}
	if config.RelayPort == "465" {
		params = append(params, "-o smtp_tls_wrappermode=yes")
	} else {
		params = append(params, "-o smtp_tls_wrappermode=no")
	}
	if config.HeloName != "" {
		params = append(params, "-o smtp_helo_name="+config.HeloName)
	}
	method, err := mail_service.SMTPAuthMethod(config.AuthMethod, config.AuthUser)
	if err != nil {
		return nil, err
	}
	if method == "NONE" {
		return append(params, "-o smtp_sasl_auth_enable=no"), nil
	}
	if config.AuthUser == "" {
		return nil, errors.New("SMTP authentication requires a username")
	}
	return append(params, "-o smtp_sasl_auth_enable=yes", "-o smtp_sasl_security_options=noanonymous", "-o smtp_sasl_tls_security_options=noanonymous", "-o smtp_sasl_mechanism_filter="+strings.ToLower(method)), nil
}

func renderRelayService(config *entity.BmRelayConfig) (string, error) {
	params, err := relayTransportParameters(config)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s unix - - n - - smtp\n  %s\n", generateSmtpServiceName(config), strings.Join(params, "\n  ")), nil
}

// ValidateSMTPCredentialText prevents line injection into Postfix SASL maps.
func ValidateSMTPCredentialText(user, password string) error {
	if strings.ContainsAny(user, "\r\n\x00\t :") || strings.ContainsAny(password, "\r\n\x00") {
		return errors.New("SMTP credentials contain unsupported control characters")
	}
	return nil
}
