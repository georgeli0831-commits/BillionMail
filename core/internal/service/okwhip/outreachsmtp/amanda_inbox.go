package outreachsmtp

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/textproto"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

const (
	maxReplyBytes = 32 << 10
	maxReplyChars = 8000
)

type AmandaInbound struct {
	Reference, Sender, MessageID, Subject, Body string
	ReceivedAt                                  int64
}

func (AmandaInbound) String() string     { return "outreachsmtp.AmandaInbound{redacted}" }
func (m AmandaInbound) GoString() string { return m.String() }

// ValidAmandaMessageID accepts a single bracketed ASCII Message-ID. A message
// identifier's local part can be longer than a mailbox local part.
func ValidAmandaMessageID(id string) bool {
	if len(id) < 5 || len(id) > 254 || id[0] != '<' || id[len(id)-1] != '>' {
		return false
	}
	addr := id[1 : len(id)-1]
	local, domain, ok := strings.Cut(addr, "@")
	if !ok || !dnsDomain.MatchString(domain) || strings.EqualFold(domain, Domain) && referencePattern.MatchString(local) {
		return false
	}
	for _, ch := range addr {
		if ch < 33 || ch > 126 {
			return false
		}
	}
	a, err := mail.ParseAddress(addr)
	return err == nil && a.Name == "" && a.Address == addr
}

func validAmandaThread(parent, refs string) bool {
	root, last, ok := strings.Cut(refs, " ")
	// A reviewed supplement may refer directly to its own outbound root.
	// A reply to a customer still needs both root and customer message IDs.
	if (!ok && root != parent) || (ok && (last != parent || !ValidAmandaMessageID(parent))) {
		return false
	}
	ref, ok := strings.CutPrefix(root, "<")
	if !ok {
		return false
	}
	ref, ok = strings.CutSuffix(ref, "@"+Domain+">")
	return ok && referencePattern.MatchString(ref)
}

var automatedFields = []string{
	"Resent-From", "Resent-Sender", "X-Forwarded-For", "X-Forwarded-To", "X-Forwarded-From",
	"X-Autoreply", "X-Autorespond", "X-Loop", "List-Id", "List-Unsubscribe",
}

var amandaHeaderFields = append([]string{"From", "In-Reply-To", "References", "Auto-Submitted", "Message-ID", "Subject", "Return-Path", "Precedence", "Content-Type", "Original-Message-ID"}, automatedFields...)

// AliMail rejects go-imap's quoted header names with BAD. Use IMAP atoms for
// this one fixed header selection only. go-imap flushes the short FETCH in a
// single Write. If the command format changes, leave the original untouched.
// Never rewrite credentials, user data or the message part requests.
var (
	amandaFetchPrefix  = regexp.MustCompile(`^T[1-9][0-9]* (?:UID )?FETCH [1-9][0-9]*(?:[:,][1-9][0-9]*)* \(UID BODY\.PEEK\[HEADER\.FIELDS \($`)
	amandaQuotedFields = []byte(`"` + strings.Join(amandaHeaderFields, `" "`) + `")]<0.8192>)` + "\r\n")
	amandaAtomFields   = []byte(strings.Join(amandaHeaderFields, " ") + ")]<0.8192>)\r\n")
)

type aliHeaderConn struct{ net.Conn }

func (c aliHeaderConn) Write(p []byte) (int, error) {
	prefix, ok := bytes.CutSuffix(p, amandaQuotedFields)
	if !ok || !amandaFetchPrefix.Match(prefix) {
		return c.Conn.Write(p)
	}
	wire := append(bytes.Clone(prefix), amandaAtomFields...)
	n, err := c.Conn.Write(wire)
	if err != nil {
		return 0, err
	}
	if n != len(wire) {
		return 0, io.ErrShortWrite
	}
	return len(p), nil
}

var autoSubject = regexp.MustCompile("(?i)^(?:fwd?|转发|自动回复|auto[ -]?reply|automatic reply|out of office|vacation reply|delivery status notification|undeliverable)(?:[:： ]|$)")

func parseAmandaHeader(raw []byte) (AmandaInbound, bool) {
	var empty AmandaInbound
	if len(raw) == 0 || len(raw) >= maxHeaderBytes || !bytes.HasSuffix(raw, []byte("\r\n\r\n")) {
		return empty, false
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return empty, false
	}
	h := msg.Header
	r, ok := replyCandidate(h)
	if !ok || !ValidAmandaRecipient(r.Sender) || len(h["Message-Id"]) != 1 || !ValidAmandaMessageID(h.Get("Message-ID")) || len(h["Subject"]) > 1 {
		return empty, false
	}
	for _, field := range automatedFields {
		if len(h[textproto.CanonicalMIMEHeaderKey(field)]) != 0 {
			return empty, false
		}
	}
	if len(h["Return-Path"]) > 1 || h.Get("Return-Path") == "<>" || len(h["Precedence"]) > 1 ||
		len(h["Content-Type"]) > 1 || strings.HasPrefix(strings.ToLower(h.Get("Content-Type")), "multipart/report") || daemonSender(r.Sender) {
		return empty, false
	}
	switch strings.ToLower(h.Get("Precedence")) {
	case "bulk", "junk", "list", "auto_reply":
		return empty, false
	}
	subj, err := (&mime.WordDecoder{CharsetReader: charset.NewReaderLabel}).DecodeHeader(h.Get("Subject"))
	if err != nil {
		return empty, false
	}
	subj = replyText(subj, 160, false)
	if autoSubject.MatchString(subj) {
		return empty, false
	}
	return AmandaInbound{Reference: r.Reference, Sender: r.Sender, MessageID: h.Get("Message-ID"), Subject: subj}, true
}

// Only approved UIDs may reach BODYSTRUCTURE or body requests. EXPUNGE can
// move an unrelated message into the same sequence slot between commands.
func scanAmanda(c *imapclient.Client, uids []imap.UID, lookup AmandaReceiptLookup, reportsOnly bool) (AmandaScan, error) {
	var result AmandaScan
	header := &imap.FetchItemBodySection{Peek: true, Specifier: imap.PartSpecifierHeader, HeaderFields: amandaHeaderFields, Partial: &imap.SectionPartial{Size: maxHeaderBytes}}
	targets := imap.UIDSetNum(uids...)
	headers, err := readSections(c, targets, header)
	if err != nil || len(headers) != len(uids) {
		return result, ErrTransport
	}
	result.Scanned = len(headers)
	approved := make(map[imap.UID]AmandaInbound)
	reports := make(map[imap.UID]AmandaDeliveryReport)
	var ids, aliIDs imap.UIDSet
	for uid, raw := range headers {
		if !targets.Contains(uid) {
			return result, ErrTransport
		}
		if aliNoticeCandidate(raw) {
			aliIDs.AddNum(uid)
			continue
		}
		if reportsOnly {
			continue
		}
		r, ok := parseAmandaHeader(raw)
		if !ok {
			ref := reportReference(raw)
			if ref == "" {
				continue
			}
			recipient, err := lookup(ref)
			if err != nil {
				return result, err
			}
			if ValidAmandaRecipient(recipient) {
				reports[uid] = AmandaDeliveryReport{Reference: ref, Recipient: recipient}
			}
			continue
		}
		recipient, err := lookup(r.Reference)
		if err != nil {
			return result, err
		}
		if strings.EqualFold(recipient, r.Sender) {
			approved[uid] = r
			ids.AddNum(uid)
		}
	}
	result.Reports, err = readDeliveryReports(c, reports)
	if err != nil {
		return result, err
	}
	if len(aliIDs) != 0 {
		ali, err := readAliReports(c, aliIDs, lookup)
		if err != nil {
			return result, err
		}
		result.Reports = append(result.Reports, ali...)
	}
	if len(approved) == 0 {
		return result, nil
	}
	meta, err := c.Fetch(ids, &imap.FetchOptions{InternalDate: true, BodyStructure: &imap.FetchItemBodyStructure{Extended: true}}).Collect()
	if err != nil || len(meta) != len(approved) {
		return result, ErrTransport
	}
	// Group by MIME path so even a full inbox usually needs only one or two
	// body requests. Never fetch an entire multipart message or an attachment.
	type group struct {
		path  []int
		ids   imap.UIDSet
		count int
	}
	var groups []*group
	parts := make(map[imap.UID]*imap.BodyStructureSinglePart)
	for _, m := range meta {
		r, ok := approved[m.UID]
		if !ok || m.InternalDate.Unix() <= 0 || m.BodyStructure == nil {
			return result, ErrTransport
		}
		r.ReceivedAt = m.InternalDate.Unix()
		approved[m.UID] = r
		path, part := replyPart(m.BodyStructure)
		if part == nil {
			continue
		}
		parts[m.UID] = part
		i := slices.IndexFunc(groups, func(g *group) bool { return slices.Equal(g.path, path) })
		if i < 0 {
			i = len(groups)
			groups = append(groups, &group{path: path})
		}
		groups[i].ids.AddNum(m.UID)
		groups[i].count++
	}
	var order []imap.UID
	for _, g := range groups {
		section := &imap.FetchItemBodySection{Peek: true, Part: g.path, Partial: &imap.SectionPartial{Size: maxReplyBytes}}
		blocks, err := readSections(c, g.ids, section)
		if err != nil || len(blocks) != g.count {
			return result, ErrTransport
		}
		for uid, block := range blocks {
			if !g.ids.Contains(uid) {
				return result, ErrTransport
			}
			r := approved[uid]
			r.Body = decodeReply(block, parts[uid])
			// A matched, subject-only message can be an explicit opt-out.
			if r.Body != "" || (r.Subject != "" && len(bytes.TrimSpace(block)) == 0) {
				approved[uid] = r
				order = append(order, uid)
			}
		}
	}
	// Preserve arrival order for two messages with the same INTERNALDATE,
	// including messages fetched in different MIME groups.
	slices.Sort(order)
	for _, uid := range order {
		result.Replies = append(result.Replies, approved[uid])
	}
	return result, nil
}

// AliMail can echo just the header names that were present, and in message
// order. Keep strict section, part, partial and literal checks for all FETCHes.
func matchingSection(v imapclient.FetchItemDataBodySection, req *imap.FetchItemBodySection) bool {
	if v.Section == nil {
		return false
	}
	if v.MatchCommand(req) {
		return true
	}
	if req.Specifier != imap.PartSpecifierHeader || len(req.HeaderFields) == 0 || len(v.Section.HeaderFields) == 0 {
		return false
	}
	seen := make(map[string]bool)
	for _, name := range v.Section.HeaderFields {
		k := textproto.CanonicalMIMEHeaderKey(name)
		if seen[k] || !slices.ContainsFunc(req.HeaderFields, func(allowed string) bool { return strings.EqualFold(allowed, name) }) {
			return false
		}
		seen[k] = true
	}
	copyReq := *req
	copyReq.HeaderFields = v.Section.HeaderFields
	return v.MatchCommand(&copyReq)
}

// Enforce a bound locally even if the server ignores the requested byte range.
func readSections(c *imapclient.Client, ids imap.NumSet, section *imap.FetchItemBodySection) (map[imap.UID][]byte, error) {
	cmd := c.Fetch(ids, &imap.FetchOptions{UID: true, BodySection: []*imap.FetchItemBodySection{section}})
	defer cmd.Close()
	out := make(map[imap.UID][]byte)
	for m := cmd.Next(); m != nil; m = cmd.Next() {
		var uid imap.UID
		var block []byte
		for it := m.Next(); it != nil; it = m.Next() {
			switch v := it.(type) {
			case imapclient.FetchItemDataUID:
				if uid != 0 {
					return nil, ErrTransport
				}
				uid = v.UID
			case imapclient.FetchItemDataBodySection:
				if block != nil || v.Literal == nil || !matchingSection(v, section) || v.Literal.Size() > section.Partial.Size {
					return nil, ErrTransport
				}
				var err error
				block, err = io.ReadAll(io.LimitReader(v.Literal, section.Partial.Size+1))
				if err != nil || int64(len(block)) > section.Partial.Size {
					return nil, ErrTransport
				}
			}
		}
		if uid == 0 || out[uid] != nil || block == nil || len(out) >= maxMessages {
			return nil, ErrTransport
		}
		out[uid] = block
	}
	if cmd.Close() != nil {
		return nil, ErrTransport
	}
	return out, nil
}

func replyPart(bs imap.BodyStructure) ([]int, *imap.BodyStructureSinglePart) {
	var path []int
	var chosen *imap.BodyStructureSinglePart
	bs.Walk(func(p []int, node imap.BodyStructure) bool {
		if len(p) > 12 || (chosen != nil && chosen.MediaType() == "text/plain") {
			return false
		}
		if d := node.Disposition(); d != nil && (!strings.EqualFold(d.Value, "inline") || d.Params["filename"] != "") {
			return false
		}
		if s, ok := node.(*imap.BodyStructureSinglePart); ok {
			if s.Filename() == "" && s.Params["filename"] == "" && (s.MediaType() == "text/plain" || s.MediaType() == "text/html" && chosen == nil) {
				path, chosen = slices.Clone(p), s
			}
			return false
		}
		return node.MediaType() != "multipart/report"
	})
	return path, chosen
}

func decodeReply(raw []byte, part *imap.BodyStructureSinglePart) string {
	if len(raw) == 0 || len(raw) > maxReplyBytes || part == nil {
		return ""
	}
	var reader io.Reader = bytes.NewReader(raw)
	switch strings.ToLower(part.Encoding) {
	case "base64":
		reader = base64.NewDecoder(base64.StdEncoding, reader)
	case "quoted-printable":
		reader = quotedprintable.NewReader(reader)
	case "", "7bit", "8bit", "binary":
	default:
		return ""
	}
	if name := part.Params["charset"]; name != "" && !strings.EqualFold(name, "utf-8") {
		var err error
		reader, err = charset.NewReaderLabel(name, reader)
		if err != nil {
			return ""
		}
	}
	decoded, err := io.ReadAll(io.LimitReader(reader, maxReplyBytes))
	if err != nil && len(raw) < maxReplyBytes {
		return ""
	}
	text := string(decoded)
	if part.MediaType() == "text/html" {
		text = replyHTML(decoded)
	}
	// Quoted copies of our original footer can include a live one-click token.
	text, _, _ = strings.Cut(text, u2Prefix)
	text = quotedTrackingURL.ReplaceAllString(text, "[link]")
	return replyText(text, maxReplyChars, true)
}

var quotedTrackingURL = regexp.MustCompile(regexp.QuoteMeta(trackingPrefix) + `[A-Za-z0-9_-]+`)

func replyText(text string, limit int, multiline bool) string {
	var b strings.Builder
	for _, r := range text {
		switch {
		case multiline && r == '\n':
			b.WriteRune(r)
		case r == '\t':
			b.WriteByte(' ')
		case unicode.IsPrint(r):
			b.WriteRune(r)
		default:
			continue
		}
		limit--
		if limit == 0 {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

// Extract visible text only. Never render markup or load external resources.
func replyHTML(raw []byte) string {
	z := html.NewTokenizer(bytes.NewReader(raw))
	var b strings.Builder
	var skip string
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			return b.String()
		}
		if kind == html.TextToken {
			if skip == "" {
				b.Write(z.Text())
			}
			continue
		}
		tag, _ := z.TagName()
		name := string(tag)
		if skip != "" {
			if kind == html.EndTagToken && name == skip {
				skip = ""
			}
			continue
		}
		switch name {
		case "style", "script", "head", "template", "iframe", "svg", "noscript":
			if kind == html.StartTagToken {
				skip = name
			}
		case "blockquote":
			if kind == html.StartTagToken {
				// Preserve quotation boundaries for opt-out classification.
				b.WriteString("\n> ")
			}
		case "br", "p", "div", "li", "tr":
			b.WriteByte('\n')
		}
	}
}
