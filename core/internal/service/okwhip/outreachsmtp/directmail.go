package outreachsmtp

import (
	"context"
	"crypto/x509"
	"io"
	"net"
	"net/smtp"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// DirectMail is a separate opt-in submission channel. The existing Amanda
// mailbox remains the reply address and is never used for authentication.
const (
	DirectMailEnabledEnv      = "BILLIONMAIL_OKWHIP_DIRECTMAIL_ENABLED"
	DirectMailPasswordFileEnv = "BILLIONMAIL_OKWHIP_DIRECTMAIL_PASSWORD_FILE"
	DirectMailFrom            = "amanda@dm." + Domain
	DirectMailReplyTo         = AmandaEmail
	directMailHost            = "smtpdm.aliyun.com"
	DirectMailEndpoint        = directMailHost + ":465"
)

type DialContext = func(context.Context, string, string) (net.Conn, error)

// DirectMailEnabled reports local configuration only, not successful SMTP
// login, delivery, recipient consent or permission to send.
func DirectMailEnabled() bool {
	secret, err := directMailPassword()
	clear(secret)
	return err == nil
}

func directMailPassword() ([]byte, error) {
	if !AmandaEnabled() || os.Getenv(DirectMailEnabledEnv) != "true" ||
		os.Getenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE") != "production-v1" ||
		os.Getenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED") != "true" ||
		os.Getenv("BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED") != "true" ||
		os.Getenv("BILLIONMAIL_OKWHIP_AMANDA_TEST_SCOPE") != "" ||
		os.Getenv("BILLIONMAIL_OKWHIP_DIRECTMAIL_PASSWORD") != "" {
		return nil, ErrDisabled
	}
	path := os.Getenv(DirectMailPasswordFileEnv)
	if !filepath.IsAbs(path) {
		return nil, ErrCredential
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, ErrCredential
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() < 8 || info.Size() > 65 {
		return nil, ErrCredential
	}
	data, err := io.ReadAll(io.LimitReader(file, 66))
	if err != nil || len(data) == 0 {
		clear(data)
		return nil, ErrCredential
	}
	if data[len(data)-1] == '\n' {
		data = data[:len(data)-1]
	}
	if len(data) < 8 || len(data) > 64 {
		clear(data)
		return nil, ErrCredential
	}
	for _, b := range data {
		if b < 33 || b > 126 {
			clear(data)
			return nil, ErrCredential
		}
	}
	return data, nil
}

// SendDirectMail takes the dedicated brokerhttp.DialDirectMail route in
// production. There is no fallback dialer or retry. submit preserves the
// uncertain result if the peer disconnects while acknowledging DATA.
func SendDirectMail(ctx context.Context, dial DialContext, msg Message) error {
	return sendDirectMail(ctx, dial, msg, nil)
}

func sendDirectMail(ctx context.Context, dial DialContext, msg Message, roots *x509.CertPool) error {
	if dial == nil {
		return ErrDisabled
	}
	if msg.Credential != "" || msg.Email != DirectMailReplyTo || msg.Name != "Amanda" || msg.Company != AmandaCompany || msg.PostalAddress != AmandaPostal {
		return ErrIdentity
	}
	if !ValidAmandaRecipient(msg.To) || strings.EqualFold(msg.To, DirectMailFrom) || !referencePattern.MatchString(msg.Reference) {
		return ErrMessage
	}
	secret, err := directMailPassword()
	if err != nil {
		return err
	}
	defer clear(secret)
	// No X-AliDM-Trace header. Keep the original Message-ID and reviewed
	// first-party links, including the unmodified unsubscribe URL.
	data, err := renderForSubmission(msg, true, true)
	if err != nil {
		return err
	}
	msg.Email = DirectMailFrom
	return verifiedSMTP(ctx, dial, DirectMailEndpoint, directMailHost, DirectMailFrom, secret, roots, func(ctx context.Context, c *smtp.Client) error {
		return submit(ctx, c, msg, data)
	})
}

type directMailLogin struct{ aliLogin }

func (a *directMailLogin) Start(s *smtp.ServerInfo) (string, []byte, error) {
	if !s.TLS || s.Name != directMailHost || a.email != DirectMailFrom {
		return "", nil, ErrAuth
	}
	return "LOGIN", nil, nil
}
