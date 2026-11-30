package mail_service

import (
	"billionmail-core/internal/service/outboundpolicy"
	"errors"
	"fmt"
	"net/smtp"
	"strings"
)

func SMTPAuthMethod(method, user string) (string, error) {
	if method == "" {
		if user == "" {
			return "NONE", nil
		}
		return "LOGIN", nil
	}
	switch method {
	case "LOGIN", "PLAIN", "CRAM-MD5", "NONE":
		return method, nil
	default:
		return "", errors.New("unsupported SMTP authentication method")
	}
}

func (e *EmailSender) authenticateSMTP(client *smtp.Client, verified bool) error {
	if err := outboundpolicy.Require(); err != nil {
		_ = client.Close()
		return err
	}
	method := e.AuthMethod
	// Keep the original local/private submission default (PLAIN).
	if method == "" {
		if e.UserName == "" {
			method = "NONE"
		} else {
			method = "PLAIN"
		}
	}
	method, err := SMTPAuthMethod(method, e.UserName)
	if err != nil {
		return err
	}
	if method == "NONE" {
		return nil
	}
	if e.UserName == "" || e.Password == "" {
		return errors.New("SMTP authentication requires username and password")
	}
	if !verified && !localSMTPSubmission(e.Host) {
		return errors.New("SMTP authentication requires verified TLS")
	}
	ok, supported := client.Extension("AUTH")
	if !ok {
		return errors.New("SMTP relay does not advertise authentication")
	}
	found := false
	for _, value := range strings.Fields(supported) {
		if strings.EqualFold(value, method) {
			found = true
		}
	}
	if !found {
		return fmt.Errorf("SMTP relay does not support selected authentication method %s", method)
	}
	var auth smtp.Auth
	switch method {
	case "LOGIN":
		auth = &smtpLoginAuth{username: e.UserName, password: e.Password}
	case "PLAIN":
		if !verified && e.Port == "25" {
			auth = &customAuth{e.UserName, e.Password}
		} else {
			auth = smtp.PlainAuth("", e.UserName, e.Password, e.Host)
		}
	case "CRAM-MD5":
		auth = smtp.CRAMMD5Auth(e.UserName, e.Password)
	}
	if err := client.Auth(&outboundAuth{auth: auth, client: client}); err != nil {
		if outboundpolicy.IsDisabled(err) {
			return err
		}
		return fmt.Errorf("SMTP selected authentication failed (%s)", method)
	}
	return nil
}

// net/smtp sends an abort/QUIT after an Auth callback error. Close first when
// policy changes so neither credentials nor these cleanup commands reach wire.
type outboundAuth struct {
	auth   smtp.Auth
	client *smtp.Client
}

func (a *outboundAuth) check() error {
	if err := outboundpolicy.Require(); err != nil {
		_ = a.client.Close()
		return err
	}
	return nil
}

func (a *outboundAuth) Start(info *smtp.ServerInfo) (string, []byte, error) {
	if err := a.check(); err != nil {
		return "", nil, err
	}
	return a.auth.Start(info)
}

func (a *outboundAuth) Next(fromServer []byte, more bool) ([]byte, error) {
	if err := a.check(); err != nil {
		return nil, err
	}
	return a.auth.Next(fromServer, more)
}

type smtpLoginAuth struct {
	username, password string
	step               int
}

func (a *smtpLoginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS && !localSMTPSubmission(server.Name) {
		return "", nil, errors.New("LOGIN requires verified TLS")
	}
	a.step = 0
	return "LOGIN", nil, nil
}
func (a *smtpLoginAuth) Next(_ []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	a.step++
	switch a.step {
	case 1:
		return []byte(a.username), nil
	case 2:
		return []byte(a.password), nil
	default:
		return nil, errors.New("unexpected LOGIN challenge")
	}
}
