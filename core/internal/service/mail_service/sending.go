package mail_service

import (
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/outboundpolicy"
	"billionmail-core/internal/service/public"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/gogf/gf/util/grand"
	"github.com/gogf/gf/v2/frame/g"
	"io"
	"mime"
	"mime/quotedprintable"
	"net/smtp"
	"strings"
	"sync"
	"time"
)

type Message struct {
	Title   string
	Content string
	Headers map[string]string
	// DispatchKey (Okwhip, 2026-12-01) identifies one recoverable queued send
	// for the HTTPS provider ledger; it is never sent as a header.
	DispatchKey string
}

// MailTitle get title of email
func (m Message) MailTitle() string {
	return mime.QEncoding.Encode("UTF-8", m.Title)
}

// MailText get content of email
func (m Message) MailText() string {
	buf := new(bytes.Buffer)
	wt := quotedprintable.NewWriter(buf)
	wt.Write([]byte(m.Content))
	wt.Close()
	return buf.String()
}

// MailHeader get headers of email
func (m Message) MailHeader() string {
	headers := ""
	for key, value := range m.Headers {
		headers += fmt.Sprintf("%s: %s\r\n", key, value)
	}
	return headers
}

// MessageID get Message-ID of email
func (m Message) MessageID() string {
	if id, ok := m.Headers["Message-ID"]; ok {
		return id
	}
	return ""
}

// SetMessageID set Message-ID of email
func (m *Message) SetMessageID(id string) {
	m.SetHeader("Message-ID", id)
}

// SetHeader set header of email
func (m *Message) SetHeader(key, value string) {
	m.Headers[key] = value
}

// SetHeaders set headers of email
func (m *Message) SetHeaders(headers map[string]string) {
	for key, value := range headers {
		m.SetHeader(key, value)
	}
}

// SetRealName set RealName header of email
func (m *Message) SetRealName(realName string) {
	m.SetHeader("RealName", mime.QEncoding.Encode("UTF-8", realName))
}

func NewMessage(title string, content string) Message {
	return Message{
		Title:   title,
		Content: content,
		Headers: make(map[string]string),
	}
}

type EmailSender struct {
	Email      string       `json:"email" v:"required|email"` // email of sender
	UserName   string       `json:"username" v:"required"`
	Host       string       `json:"host" v:"required"`     // SMTP server address
	Port       string       `json:"port" v:"required"`     // SMTP server port
	Password   string       `json:"password" v:"required"` // SMTP password
	SNI        string       `json:"sni"`                   // Legacy field; never overrides peer identity
	AuthMethod string       `json:"auth_method"`
	HeloName   string       `json:"helo_name"`
	RequireTLS bool         `json:"-"` // External relay calls require verified TLS on every port
	client     *smtp.Client // persistent SMTP client connection
	mutex      sync.Mutex   // mutex for thread safety
	connected  bool         // connection status
}

type customAuth struct {
	Username, Password string
}

func (a *customAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	return "PLAIN", []byte("\x00" + a.Username + "\x00" + a.Password), nil
}

func (a *customAuth) Next(fromServer []byte, more bool) ([]byte, error) {
	if more {
		return nil, errors.New("unexpected server response")
	}
	return nil, nil
}

func NewEmailSender() *EmailSender {
	e := &EmailSender{
		Host:      "localhost",
		Port:      "25",
		connected: false,
	}

	if public.IsRunningInContainer() {
		e.Host = "postfix"
		// e.Port = "587"
		// e.SNI, _ = public.DockerEnv("BILLIONMAIL_HOSTNAME")
	}

	return e
}

func NewEmailSenderWithLocal(email string) (es *EmailSender, err error) {
	// Okwhip modification, 2026-12-01: with the owner's HTTPS provider on, no
	// SMTP credentials are read; the message gate replaces the SMTP gate.
	if httpsProviderActive() {
		if err = outboundpolicy.RequireMessages(); err != nil {
			return nil, err
		}
		es = NewEmailSender()
		es.Email, es.UserName = email, email
		return es, nil
	}
	if err = outboundpolicy.Require(); err != nil {
		return nil, err
	}
	es = NewEmailSender()

	es.Email = email
	es.UserName = email
	es.Password, err = PasswordPlainByEmail(context.Background(), email)

	if err != nil {
		return
	}

	if !es.IsConfigured() {
		err = errors.New("Email Sender not configured")
		return
	}

	return
}

// PasswordPlainByEmail
func PasswordPlainByEmail(ctx context.Context, email string) (string, error) {
	if err := outboundpolicy.Require(); err != nil {
		return "", err
	}
	val, err := g.DB().Model("mailbox").Where("username", email).Value("password_encode")
	if err != nil {
		return "", fmt.Errorf("query password failed: %w", err)
	}
	if val.IsEmpty() {
		return "", fmt.Errorf("password not found for %s", email)
	}
	rawHex, err := hex.DecodeString(val.String())
	if err != nil {
		return "", fmt.Errorf("hex decode failed: %w", err)
	}
	plainBytes, err := base64.StdEncoding.DecodeString(string(rawHex))
	if err != nil {
		return "", fmt.Errorf("base64 decode failed: %w", err)
	}
	return string(plainBytes), nil
}

// Close closes the SMTP connection
func (e *EmailSender) Close() {
	_ = e.Disconnect()
}

// Connect establishes an SMTP connection
func (e *EmailSender) Connect() error {
	e.mutex.Lock()
	defer e.mutex.Unlock()

	if err := outboundpolicy.Require(); err != nil {
		e.closeSMTP()
		return err
	}
	if e.connected && e.client != nil {
		// Connection already exists
		return nil
	}

	var err error

	if e.isSecure() {
		err = e.connectWithSSL()
	} else {
		err = e.connectPlain()
	}

	if err != nil {
		e.connected = false
		e.client = nil
		return err
	}

	e.connected = true
	return nil
}

// connectWithSSL establishes an identity-verified implicit TLS connection.
func (e *EmailSender) connectWithSSL() error { return e.connectSMTP(true) }

// connectPlain preserves private local submission; external peers require STARTTLS.
func (e *EmailSender) connectPlain() error { return e.connectSMTP(false) }

// Disconnect closes the SMTP connection
func (e *EmailSender) Disconnect() error {
	e.mutex.Lock()
	defer e.mutex.Unlock()

	if !outboundpolicy.Enabled() {
		e.closeSMTP()
		return nil
	}
	if !e.connected || e.client == nil {
		return nil
	}

	err := e.client.Quit()
	if err != nil {
		// Force close connection if Quit fails
		_ = e.client.Close()
		g.Log().Warning(context.Background(), "Error closing SMTP connection: ", err)
	}

	e.connected = false
	e.client = nil
	return err
}

// closeSMTP closes locally, without QUIT, RSET or another SMTP command. Call
// with the sender mutex held, or before its connection becomes shared.
func (e *EmailSender) closeSMTP() {
	if e.client != nil {
		_ = e.client.Close()
	}
	e.connected = false
	e.client = nil
}

// GenerateMessageID generates a unique Message-ID for email
func (e *EmailSender) GenerateMessageID() string {
	randomBytes := grand.B(16)
	randomID := hex.EncodeToString(randomBytes)
	timestampMillis := time.Now().UnixMilli()

	domain := strings.SplitN(e.Email, "@", 2)
	domainPart := "billionmail"
	if len(domain) > 1 {
		domainPart = domain[1]
	}

	return fmt.Sprintf("<%d.%s@%s>", timestampMillis, randomID, domainPart)
}

// Send sends an email to specified recipients
func (e *EmailSender) Send(message Message, recipients []string) error {
	return e.sendWithGuard(message, recipients, nil)
}

func (e *EmailSender) sendWithGuard(message Message, recipients []string, guard func() error) error {
	// The route is decided once per message, so SMTP is never a fallback.
	https := httpsProviderActive()
	gate := outboundpolicy.Require
	if https {
		gate = outboundpolicy.RequireMessages
	}
	if err := gate(); err != nil {
		e.mutex.Lock()
		e.closeSMTP()
		e.mutex.Unlock()
		return err
	}
	if len(recipients) == 0 {
		return fmt.Errorf("no recipients specified")
	}

	e.mutex.Lock()
	defer e.mutex.Unlock()

	// Policy failures never enter SMTP or its automatic reconnect retry.
	if guard != nil {
		if err := guard(); err != nil {
			return err
		}
	}
	// Okwhip modification, 2026-12-01: the HTTPS provider replaces SMTP
	// entirely while it is switched on; there is no SMTP fallback.
	if https {
		return e.sendHTTPS(message, recipients)
	}

	// Make sure we have a connection
	if !e.connected || e.client == nil {
		e.mutex.Unlock()
		if err := e.Connect(); err != nil {
			e.mutex.Lock()
			return fmt.Errorf("failed to connect: %w", err)
		}
		e.mutex.Lock()
	}

	// Re-check immediately before each SMTP envelope, including reconnect retries.
	if guard != nil {
		if err := guard(); err != nil {
			return err
		}
	}
	// Try to send the message, with reconnect on failure
	dataStarted, err := e.doSend(message, recipients)
	if err != nil {
		if outboundpolicy.IsDisabled(err) {
			return err
		}
		if blocked := outboundpolicy.Require(); blocked != nil {
			e.closeSMTP()
			if dataStarted {
				return err // Never reclassify an uncertain DATA handoff as pending.
			}
			return blocked
		}
		// Connection might be stale, try to reconnect once
		g.Log().Debug(context.Background(), "SMTP send failed, attempting reconnection")

		// Clean up
		e.closeSMTP()

		// Try to reconnect
		e.mutex.Unlock()
		if connectErr := e.Connect(); connectErr != nil {
			e.mutex.Lock()
			if dataStarted && outboundpolicy.IsDisabled(connectErr) {
				return err
			}
			return fmt.Errorf("reconnect failed: %w", connectErr)
		}
		e.mutex.Lock()

		// Try sending again after reconnect. A prior SMTP attempt may already
		// have handed off DATA. A retry lookup outage cannot turn that outcome
		// back into unstarted/pending work at the queue boundary.
		if guard != nil {
			if guardErr := guard(); guardErr != nil {
				var unavailable *suppression.LookupError
				if errors.As(guardErr, &unavailable) || (dataStarted && outboundpolicy.IsDisabled(guardErr)) {
					return err
				}
				return guardErr
			}
		}
		_, retryErr := e.doSend(message, recipients)
		if dataStarted && outboundpolicy.IsDisabled(retryErr) {
			return err
		}
		return retryErr
	}

	return nil
}

// doSend performs the actual message sending
func (e *EmailSender) doSend(message Message, recipients []string) (dataStarted bool, result error) {
	// Add default headers if not present
	if message.Headers == nil {
		message.Headers = make(map[string]string)
	}

	// Add Message-ID if not already set
	if _, exists := message.Headers["Message-ID"]; !exists {
		message.Headers["Message-ID"] = e.GenerateMessageID()
	}

	// Add Date if not already set
	if _, exists := message.Headers["Date"]; !exists {
		message.Headers["Date"] = time.Now().Format(time.RFC1123Z)
	}

	// Default Content-Type if not already set
	if _, exists := message.Headers["Content-Type"]; !exists {
		message.Headers["Content-Type"] = "text/html; charset=utf-8"
	}

	// Default From header
	from := fmt.Sprintf("%s <%s>", strings.Split(e.Email, "@")[0], e.Email)

	if v, exists := message.Headers["RealName"]; exists {
		from = fmt.Sprintf("%s <%s>", v, e.Email)
		delete(message.Headers, "RealName")
	}

	if v, exists := message.Headers["From"]; exists {
		from = v
		delete(message.Headers, "From")
	}

	// Build email message with headers
	headerString := fmt.Sprintf("From: %s\r\n", from) +
		fmt.Sprintf("To: %s\r\n", strings.Join(recipients, ",")) +
		fmt.Sprintf("Subject: %s\r\n", message.MailTitle()) +
		"MIME-Version: 1.0\r\n" +
		"Content-Transfer-Encoding: quoted-printable\r\n" +
		"X-Mailer: BillionMail\r\n" +
		message.MailHeader() +
		"\r\n" +
		message.MailText() +
		"\r\n"

	msg := []byte(headerString)

	var err error

	defer func() {
		if !outboundpolicy.Enabled() {
			e.closeSMTP()
			return
		}
		// Reset the connection state if sending fails
		if err != nil {
			if err = e.client.Reset(); err != nil {
				g.Log().Warning(context.Background(), "SMTP reset: %w", err)
			}
		}
	}()

	// Set the sender
	// MAIL FROM
	if err = outboundpolicy.Require(); err != nil {
		return false, err
	}
	if err = e.client.Mail(e.Email); err != nil {
		return false, fmt.Errorf("SMTP mail: %w", err)
	}

	// Set the recipients
	// RCPT TO
	for _, to := range recipients {
		if err = outboundpolicy.Require(); err != nil {
			return false, err
		}
		if err = e.client.Rcpt(to); err != nil {
			return false, fmt.Errorf("SMTP rcpt: %w", err)
		}
	}

	// Get a writer for the message body
	var w io.WriteCloser
	if err = outboundpolicy.Require(); err != nil {
		return false, err
	}
	dataStarted = true // A subsequent failure cannot prove that DATA was unstarted.
	w, err = e.client.Data()
	if err != nil {
		return true, fmt.Errorf("SMTP data: %w", err)
	}

	// Write the message
	if !outboundpolicy.Enabled() {
		err = errors.New("SMTP DATA interrupted by outbound policy; delivery outcome is uncertain")
		return true, err
	}
	if _, err = w.Write(msg); err != nil {
		return true, fmt.Errorf("SMTP write: %w", err)
	}

	// Close the writer
	if !outboundpolicy.Enabled() {
		err = errors.New("SMTP DATA interrupted by outbound policy; delivery outcome is uncertain")
		return true, err
	}
	if err = w.Close(); err != nil {
		return true, fmt.Errorf("SMTP close writer: %w", err)
	}

	return true, nil
}

// isSecure check if TLS connection is needed
func (e *EmailSender) isSecure() bool {
	// usually,
	// port 465 is used for SMTP with SSL (implicit TLS)
	// port 587 is used for SMTP with STARTTLS (explicit TLS)
	if e.Port == "465" {
		return true
	} else if e.Port == "587" {
		// We will use STARTTLS if the port is 587
		return false
	}
	return false
}

// IsConfigured check if Email notification is configured
func (e *EmailSender) IsConfigured() bool {
	e.Email = strings.TrimSpace(e.Email)
	e.Host = strings.TrimSpace(e.Host)
	e.Port = strings.TrimSpace(e.Port)
	e.UserName = strings.TrimSpace(e.UserName)
	e.Password = strings.TrimSpace(e.Password)

	if e.UserName == "" || e.Host == "" || e.Port == "" || e.Password == "" || e.Email == "" {
		return false
	}

	if e.Host != "postfix" && !public.IsHost(e.Host) {
		g.Log().Warning(context.Background(), "Host is not a valid host: ", e.Host)
		return false
	}

	if err := g.Validator().Data(e).Run(context.Background()); err != nil {
		g.Log().Warning(context.Background(), "Email sender validation failed: ", err)
		return false
	}

	return true
}
