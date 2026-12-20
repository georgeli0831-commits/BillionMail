package outreachsmtp

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/mail"
	"os"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

const (
	aliIMAPHost    = "imap.qiye.aliyun.com"
	AliIMAPAddress = aliIMAPHost + ":993"
	maxMessages    = 50
	maxHeaderBytes = 8192
)

// ReplyCandidate contains only the fields needed for a receipt lookup.
// Never return IMAP payloads, account errors or message headers to the UI.
type ReplyCandidate struct {
	Reference, Sender string
}
type Inbox struct {
	Scanned    int
	Candidates []ReplyCandidate
}

func ReadInbox(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), email, credential string, scan bool) (Inbox, error) {
	return readInbox(ctx, dial, email, credential, scan, nil)
}

func readInbox(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), email, credential string, scan bool, roots *x509.CertPool) (Inbox, error) {
	read := readInboxHeaders
	if !scan {
		read = nil
	}
	return readMailbox(ctx, dial, email, credential, roots, read)
}

// A nil reader checks authentication only. Both inbox readers use the same
// verified TLS session and read-only mailbox. Each bounds its own requests.
func readMailbox[T any](ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), email, credential string, roots *x509.CertPool, read func(*imapclient.Client, *imap.SelectData) (T, error)) (T, error) {
	var empty T
	if os.Getenv(AliEnabledEnv) != "true" || dial == nil {
		return empty, ErrDisabled
	}
	if ProviderOf(credential) != ProviderAliyun {
		return empty, ErrCredential
	}
	secret, err := openCredential(email, credential)
	if err != nil {
		return empty, err
	}
	defer clear(secret)
	ctx, cancel := context.WithTimeout(ctx, 32*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		return empty, ErrTransport
	}
	raw, err := dial(ctx, "tcp", AliIMAPAddress)
	if err != nil || raw == nil {
		return empty, ErrTransport
	}
	defer raw.Close()
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	defer stop()
	conn := tls.Client(raw, &tls.Config{ServerName: aliIMAPHost, RootCAs: roots, MinVersion: tls.VersionTLS12})
	if conn.HandshakeContext(ctx) != nil {
		return empty, ErrTransport
	}
	c := imapclient.New(aliHeaderConn{conn}, nil)
	defer c.Close()
	if c.WaitGreeting() != nil || c.State() != imap.ConnStateNotAuthenticated {
		return empty, ErrTransport
	}
	if c.Login(email, string(secret)).Wait() != nil {
		return empty, ErrAuth
	}
	clear(secret)
	defer func() { _ = c.Logout().Wait() }()
	if read == nil {
		return empty, nil
	}
	box, err := c.Select("INBOX", &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil || box == nil || !box.ReadOnly {
		return empty, ErrTransport
	}
	return read(c, box)
}

func readInboxHeaders(c *imapclient.Client, box *imap.SelectData) (Inbox, error) {
	if box.NumMessages == 0 {
		return Inbox{}, nil
	}
	var numbers imap.SeqSet
	first := uint32(1)
	if box.NumMessages > maxMessages {
		first = box.NumMessages - maxMessages + 1
	}
	numbers.AddRange(first, box.NumMessages)
	section := &imap.FetchItemBodySection{Peek: true, Specifier: imap.PartSpecifierHeader, HeaderFields: []string{"From", "In-Reply-To", "References", "Auto-Submitted"}, Partial: &imap.SectionPartial{Size: maxHeaderBytes}}
	messages, err := c.Fetch(numbers, &imap.FetchOptions{BodySection: []*imap.FetchItemBodySection{section}}).Collect()
	if err != nil || len(messages) > maxMessages {
		return Inbox{}, ErrTransport
	}
	out := Inbox{Scanned: len(messages)}
	for _, m := range messages {
		if r, ok := replyHeader(m.FindBodySection(section)); ok {
			out.Candidates = append(out.Candidates, r)
		}
	}
	return out, nil
}

func replyHeader(raw []byte) (ReplyCandidate, bool) {
	var zero ReplyCandidate
	if len(raw) == 0 || len(raw) > maxHeaderBytes || !bytes.HasSuffix(raw, []byte("\r\n\r\n")) {
		return zero, false
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return zero, false
	}
	h := msg.Header
	return replyCandidate(h)
}

func replyCandidate(h mail.Header) (ReplyCandidate, bool) {
	var zero ReplyCandidate
	if len(h["From"]) != 1 || len(h["In-Reply-To"]) > 1 || len(h["References"]) > 1 || len(h["Auto-Submitted"]) > 1 {
		return zero, false
	}
	if auto := strings.TrimSpace(h.Get("Auto-Submitted")); len(h["Auto-Submitted"]) != 0 && !strings.EqualFold(auto, "no") {
		return zero, false
	}
	from, err := mail.ParseAddress(h.Get("From"))
	if err != nil || !validRecipient(from.Address) {
		return zero, false
	}
	ids := strings.Fields(h.Get("In-Reply-To"))
	if len(h["In-Reply-To"]) == 0 {
		refs := strings.Fields(h.Get("References"))
		if len(refs) > 0 {
			ids = refs[len(refs)-1:]
		}
	}
	if len(ids) != 1 {
		return zero, false
	}
	id, ok := strings.CutPrefix(ids[0], "<")
	if !ok {
		return zero, false
	}
	ref, ok := strings.CutSuffix(id, "@"+Domain+">")
	if !ok || !referencePattern.MatchString(ref) {
		return zero, false
	}
	return ReplyCandidate{ref, strings.ToLower(from.Address)}, true
}
