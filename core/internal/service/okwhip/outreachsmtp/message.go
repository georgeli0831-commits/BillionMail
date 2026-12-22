package outreachsmtp

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	Domain   = "okwhiptrade.com"
	u2Origin = "https://console.okwhipwholesale.com"
	u2Prefix = u2Origin + "/api/okwhip/unsubscribe?token="
)

var (
	ErrIdentity      = errors.New("请使用开发域名的个人邮箱和本人姓名")
	ErrMessage       = errors.New("请检查单个收件地址、正文、运营主体、邮寄地址和退订链接")
	referencePattern = regexp.MustCompile(`^ws-[0-9a-f]{32}$`)
	senderLocal      = regexp.MustCompile(`^[a-z0-9]+(?:[._-][a-z0-9]+)*$`)
	personName       = regexp.MustCompile(`^[\p{L}][\p{L}\p{M} .’'·-]*$`)
	dnsDomain        = regexp.MustCompile(`(?i)^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
)

// Message is an internal, single-recipient delivery envelope. The sender,
// company and address come from the approved server-side settings. The U2
// issuer must have created the URL for this exact recipient and task.
type Message struct {
	Tracking               *AmandaTracking `json:"-"`
	Design                 *Design         `json:"-"`
	Reference              string          `json:"-"`
	Email, Name            string
	Credential             string `json:"-"`
	To, Subject, Body      string
	Company, PostalAddress string
	UnsubscribeURL         string `json:"-"`
	InReplyTo, References  string `json:"-"`
	AutoReply              bool   `json:"-"`
}

// A diagnostic must not expose the envelope, ciphertext or one-click token.
func (Message) String() string     { return "outreachsmtp.Message{redacted}" }
func (m Message) GoString() string { return m.String() }

func validSender(email string) bool {
	local, domain, ok := strings.Cut(email, "@")
	if !ok || domain != Domain || len(local) > 64 || !senderLocal.MatchString(local) {
		return false
	}
	switch local {
	case "contact", "noreply", "no-reply", "postmaster", "abuse", "info", "sales", "support", "admin", "marketing":
		return false
	}
	return true
}

func ValidateIdentity(email, name string) error {
	if !validSender(email) || strings.TrimSpace(name) != name || utf8.RuneCountInString(name) > 80 || !personName.MatchString(name) {
		return ErrIdentity
	}
	return nil
}

func validRecipient(v string) bool {
	local, domain, ok := strings.Cut(v, "@")
	if !ok || len(v) > 254 || len(local) > 64 || !dnsDomain.MatchString(domain) ||
		strings.IndexFunc(local, func(c rune) bool { return c < 33 || c > 126 }) >= 0 {
		return false
	}
	a, err := mail.ParseAddress(v)
	return err == nil && a.Name == "" && a.Address == v
}

func validLink(link string) bool {
	token, ok := strings.CutPrefix(link, u2Prefix)
	if !ok || len(token) != 43 {
		return false
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(token)
	return err == nil && len(decoded) == 32
}

func validText(v string, min, max int, multiline bool) bool {
	if len(v) > max*utf8.UTFMax || !utf8.ValidString(v) || utf8.RuneCountInString(strings.TrimSpace(v)) < min || utf8.RuneCountInString(v) > max {
		return false
	}
	for _, r := range v {
		if multiline && r == '\n' {
			continue
		}
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

const optOutText = "To stop receiving these emails, reply \"unsubscribe\" or use this link:\n"

func render(m Message) ([]byte, error) { return renderEnvelope(m, false) }

func renderEnvelope(m Message, amanda bool) ([]byte, error) {
	return renderForSubmission(m, amanda, false)
}

func renderForSubmission(m Message, amanda, directMail bool) ([]byte, error) {
	if m.Tracking != nil && (!amanda || m.Reference == "" || !m.Tracking.valid(m.Design)) {
		return nil, ErrMessage
	}
	if err := ValidateIdentity(m.Email, m.Name); err != nil {
		return nil, err
	}
	body := strings.ReplaceAll(m.Body, "\r\n", "\n")
	postal := strings.ReplaceAll(m.PostalAddress, "\r\n", "\n")
	if !validRecipient(m.To) || !validLink(m.UnsubscribeURL) || !validText(m.Subject, 1, 160, false) ||
		!validText(body, 1, 32000, true) || !validText(m.Company, 2, 200, false) || !validText(postal, 10, 600, true) {
		return nil, ErrMessage
	}
	// Bind the wire Message-ID to the random delivery reference. No recipient
	// data, credentials, or unsubscribe secret is used as an identifier.
	id := m.Reference
	if id == "" {
		var b [16]byte
		if _, err := rand.Read(b[:]); err != nil {
			return nil, ErrTransport
		}
		id = fmt.Sprintf("%x", b)
	} else if !referencePattern.MatchString(id) {
		return nil, ErrMessage
	}
	name := m.Name
	footer := "-- \n" + strings.TrimSpace(m.Company) + "\n" + strings.TrimSpace(postal) + "\n" + optOutText + m.UnsubscribeURL
	if amanda {
		name = AmandaDisplayName
		footer = AmandaFooter(m.UnsubscribeURL)
	}
	from := (&mail.Address{Name: name, Address: m.Email}).String()
	replyTo := from
	if directMail {
		if !amanda || m.Email != DirectMailReplyTo || m.InReplyTo != "" || m.References != "" || m.AutoReply {
			return nil, ErrIdentity
		}
		from = (&mail.Address{Name: AmandaDisplayName, Address: DirectMailFrom}).String()
	}
	var out bytes.Buffer
	fmt.Fprintf(&out, "From: %s\r\nReply-To: %s\r\nTo: %s\r\n", from, replyTo, m.To)
	fmt.Fprintf(&out, "Subject: %s\r\n", mime.BEncoding.Encode("utf-8", m.Subject))
	fmt.Fprintf(&out, "Date: %s\r\nMessage-ID: <%s@%s>\r\n", time.Now().UTC().Format(time.RFC1123Z), id, Domain)
	if m.InReplyTo != "" || m.References != "" || m.AutoReply {
		if !amanda || !validAmandaThread(m.InReplyTo, m.References) {
			return nil, ErrMessage
		}
		if m.AutoReply {
			out.WriteString("Auto-Submitted: auto-replied\r\nX-Auto-Response-Suppress: All\r\n")
		}
		fmt.Fprintf(&out, "In-Reply-To: %s\r\nReferences: %s\r\n", m.InReplyTo, m.References)
	}
	fmt.Fprintf(&out, "List-Unsubscribe: <%s>\r\nList-Unsubscribe-Post: List-Unsubscribe=One-Click\r\n", m.UnsubscribeURL)
	if m.Design != nil {
		if !amanda || m.InReplyTo != "" || m.References != "" || m.AutoReply {
			return nil, ErrMessage
		}
		return renderDesign(&out, m, id, footer)
	}
	out.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n")
	w := quotedprintable.NewWriter(&out)
	_, err := fmt.Fprintf(w, "%s\n\n%s\n", strings.TrimSpace(body), footer)
	if err != nil || w.Close() != nil {
		return nil, ErrMessage
	}
	return out.Bytes(), nil
}
