package outreachsmtp

import (
	"context"
	"crypto/x509"
	"net"
	"net/smtp"
	"os"
	"strings"
)

const (
	AliEnabledEnv  = "BILLIONMAIL_OKWHIP_ALIMAIL_ENABLED"
	aliSMTPHost    = "smtp.qiye.aliyun.com"
	AliSMTPAddress = aliSMTPHost + ":465"
)

// CheckSMTP only authenticates an AliMail client password. It is deliberately
// separate from Send so it can run while all delivery gates stay closed.
func CheckSMTP(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), email, credential string) error {
	return checkSMTP(ctx, dial, email, credential, nil)
}

func checkSMTP(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), email, credential string, roots *x509.CertPool) error {
	if dial == nil || os.Getenv(AliEnabledEnv) != "true" {
		return ErrDisabled
	}
	if ProviderOf(credential) != ProviderAliyun {
		return ErrCredential
	}
	return withSMTP(ctx, dial, email, credential, roots, func(ctx context.Context, c *smtp.Client) error {
		if ctx.Err() != nil || c.Quit() != nil {
			return ErrTransport
		}
		return nil
	})
}

// aliLogin is used only if the verified AliMail endpoint advertises LOGIN
// without PLAIN. Never try another mechanism after an authentication error.
type aliLogin struct {
	email    string
	password []byte
	step     int
}

func (a *aliLogin) Start(s *smtp.ServerInfo) (string, []byte, error) {
	if !s.TLS || s.Name != aliSMTPHost {
		return "", nil, ErrAuth
	}
	return "LOGIN", nil, nil
}

func (a *aliLogin) Next(challenge []byte, more bool) ([]byte, error) {
	if !more {
		if a.step != 2 {
			return nil, ErrAuth
		}
		return nil, nil
	}
	prompt := strings.ToLower(strings.TrimSpace(string(challenge)))
	switch {
	case a.step == 0 && (prompt == "username:" || prompt == "username" || prompt == ""):
		a.step++
		return []byte(a.email), nil
	case a.step == 1 && (prompt == "password:" || prompt == "password" || prompt == ""):
		a.step++
		return a.password, nil
	default:
		return nil, ErrAuth
	}
}
