package mail_service

// Okwhip modification, 2026-12-01: when the owner switches on the HTTPS email
// provider, every EmailSender message goes through it and SMTP is never
// connected. Postfix-side features (sender/recipient BCC rules, DKIM signing by
// the local MTA) do not apply on this path; the provider signs with its own
// verified-domain DKIM.

import (
	"billionmail-core/internal/service/okwhip/mailprovider"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"mime"
	"net/mail"
	"strings"
	"time"
)

// httpsProviderActive is a test seam over mailprovider.Active.
var httpsProviderActive = mailprovider.Active

// HTTPSProviderActive reports whether sends go through the HTTPS provider.
func HTTPSProviderActive() bool { return httpsProviderActive() }

// httpsDeliver is a test seam over mailprovider.Deliver.
var httpsDeliver = mailprovider.Deliver

func (e *EmailSender) httpsMail(message Message, recipients []string) (mailprovider.Mail, error) {
	headers := map[string]string{}
	for key, value := range message.Headers {
		headers[key] = value
	}
	from := (&mail.Address{Name: strings.Split(e.Email, "@")[0], Address: e.Email}).String()
	if v, ok := headers["RealName"]; ok {
		name, err := new(mime.WordDecoder).DecodeHeader(v)
		if err != nil {
			name = v
		}
		from = (&mail.Address{Name: name, Address: e.Email}).String()
	}
	if v, ok := headers["From"]; ok {
		parsed, err := mail.ParseAddress(v)
		// The From address must stay the local mailbox this sender was built for.
		if err != nil || !strings.EqualFold(parsed.Address, e.Email) {
			return mailprovider.Mail{}, mailprovider.ErrSender
		}
		from = parsed.String()
	}
	messageID := headers["Message-ID"]
	if messageID == "" {
		messageID = e.GenerateMessageID()
	}
	m := mailprovider.Mail{From: from, To: recipients, Subject: message.Title, ReplyTo: headers["Reply-To"], Headers: map[string]string{}}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(headers["Content-Type"])), "text/plain") {
		m.Text = message.Content
	} else {
		m.HTML = message.Content
	}
	for key, value := range headers {
		canonical := strings.ToLower(key)
		if strings.HasPrefix(canonical, "list-") || strings.HasPrefix(canonical, "x-") {
			m.Headers[canonicalHeader(key)] = value
		}
	}
	sum := sha256.Sum256([]byte(messageID + "\n" + strings.Join(recipients, "\n")))
	m.IdempotencyKey = "bm-" + hex.EncodeToString(sum[:])[:48]
	if message.DispatchKey != "" {
		m.DispatchKey, m.MessageID = message.DispatchKey, messageID
	}
	return m, nil
}

func canonicalHeader(key string) string {
	switch strings.ToLower(key) {
	case "list-unsubscribe":
		return "List-Unsubscribe"
	case "list-unsubscribe-post":
		return "List-Unsubscribe-Post"
	case "list-id":
		return "List-Id"
	}
	if strings.HasPrefix(strings.ToLower(key), "x-") {
		return "X-" + key[2:]
	}
	return key
}

// sendHTTPS sends once with no automatic retry; the caller holds e.mutex.
func (e *EmailSender) sendHTTPS(message Message, recipients []string) error {
	e.closeSMTP()
	m, err := e.httpsMail(message, recipients)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	if _, err := httpsDeliver(ctx, m); err != nil {
		return fmt.Errorf("HTTPS 邮件发送：%w", err)
	}
	return nil
}
