package mail_service

import (
	"billionmail-core/internal/service/outboundpolicy"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const SMTPCAFileEnv = "BILLIONMAIL_SMTP_CA_FILE"
const defaultSMTPCAFile = "/etc/ssl/certs/ca-certificates.crt"

var smtpDNSName = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)
var smtpCAPath = regexp.MustCompile(`^/[A-Za-z0-9/_.-]+$`)

// SMTPTrustFile is shared with generated Postfix policy. An override must be
// mounted at this same path in both containers; it is not a per-request setting.
func SMTPTrustFile() (string, error) {
	path := os.Getenv(SMTPCAFileEnv)
	if path == "" {
		return defaultSMTPCAFile, nil
	}
	if !filepath.IsAbs(path) || !smtpCAPath.MatchString(path) {
		return "", errors.New("SMTP trust bundle must be an absolute configuration-safe path")
	}
	return path, nil
}

// VerifiedSMTPTLSConfig always verifies the configured peer, never HELO or the
// legacy SNI field. Go verifies IP SANs and omits SNI for IP literals.
func VerifiedSMTPTLSConfig(host string) (*tls.Config, error) {
	if host == "" || strings.TrimSpace(host) != host || (net.ParseIP(host) == nil && !smtpDNSName.MatchString(host)) {
		return nil, errors.New("invalid SMTP peer identity")
	}
	config := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: host}
	path, err := SMTPTrustFile()
	if err != nil {
		return nil, err
	}
	if os.Getenv(SMTPCAFileEnv) != "" {
		roots, err := x509.SystemCertPool()
		if err != nil {
			return nil, fmt.Errorf("load system SMTP trust: %w", err)
		}
		pem, err := os.ReadFile(path)
		if err != nil {
			return nil, errors.New("cannot read configured SMTP trust bundle")
		}
		if !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("configured SMTP trust bundle contains no CA certificates")
		}
		config.RootCAs = roots
	}
	return config, nil
}

func localSMTPSubmission(host string) bool {
	return host == "localhost" || host == "postfix" || (net.ParseIP(host) != nil && net.ParseIP(host).IsLoopback())
}

func (e *EmailSender) connectSMTP(implicit bool) (err error) {
	if err = outboundpolicy.Require(); err != nil {
		return err
	}
	requireTLS := implicit || e.RequireTLS || e.Port == "587" || !localSMTPSubmission(e.Host)
	var tlsConfig *tls.Config
	if requireTLS {
		tlsConfig, err = VerifiedSMTPTLSConfig(e.Host)
		if err != nil {
			return err
		}
		if e.SNI != "" && e.SNI != e.Host {
			return errors.New("SMTP SNI cannot override the relay hostname")
		}
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(e.Host, e.Port), 10*time.Second)
	if err != nil {
		return fmt.Errorf("SMTP dial: %w", err)
	}
	defer func() {
		if err != nil {
			_ = conn.Close()
		}
	}()
	if err = conn.SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
		return err
	}
	if implicit {
		tlsConn := tls.Client(conn, tlsConfig)
		if err = tlsConn.Handshake(); err != nil {
			return fmt.Errorf("SMTP TLS identity verification: %w", err)
		}
		conn = tlsConn
	}
	if err = outboundpolicy.Require(); err != nil {
		return err
	}
	client, err := smtp.NewClient(conn, e.Host)
	if err != nil {
		return fmt.Errorf("new SMTP client: %w", err)
	}
	defer func() {
		if err != nil {
			_ = client.Close()
		}
	}()
	if e.HeloName != "" {
		if !smtpDNSName.MatchString(e.HeloName) {
			return errors.New("invalid SMTP HELO name")
		}
		if err = client.Hello(e.HeloName); err != nil {
			return err
		}
	}
	if requireTLS && !implicit {
		if err = outboundpolicy.Require(); err != nil {
			return err
		}
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return errors.New("SMTP relay does not advertise required STARTTLS")
		}
		if err = client.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf("SMTP STARTTLS identity verification: %w", err)
		}
	}
	if err = e.authenticateSMTP(client, requireTLS); err != nil {
		return err
	}
	if err = conn.SetDeadline(time.Time{}); err != nil {
		return err
	}
	e.client = client
	return nil
}
