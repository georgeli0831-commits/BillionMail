package outreachsmtp

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"mime"
	"net/mail"
	"net/textproto"
	"regexp"
	"strings"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"golang.org/x/net/html/charset"
)

const aliNoticeSender = "no-reply@mailsupport.aliyun.com"

var (
	aliFrequencyCode = regexp.MustCompile(`(?i)\bESO_FRECTRL\b`)
	aliSpamCode      = regexp.MustCompile(`(?i)\bESO_LOCAL_SPAM\b`)
	aliEchoedAddress = regexp.MustCompile(`[^\s<>():;,，；：\[\]]+@[^\s<>():;,，；：\[\]]+`)
	aliOriginalCode  = regexp.MustCompile(`^[a-fA-F0-9]{32}$`)
	aliReportFields  = []string{"To", "Received", "X-Aliyun-Bounce", "X-Aliyun-Bounce-Original-Mail", "X-Aliyun-Srvtype", "X-Aliyun-Sitetype", "X-Aliyun-Sitename"}
)

func aliPolicyCode(diagnostic string) string {
	// SMTP and delivery notices can echo the recipient. Ignore markers in
	// the address, while retaining real codes next to it (CODE:<address>).
	diagnostic = aliEchoedAddress.ReplaceAllString(diagnostic, " ")
	switch {
	case aliFrequencyCode.MatchString(diagnostic):
		return "ali_frequency"
	case aliSpamCode.MatchString(diagnostic):
		return "ali_spam"
	default:
		return ""
	}
}

func aliHeader(raw []byte) mail.Header {
	if len(raw) >= maxHeaderBytes || !bytes.HasSuffix(raw, []byte("\r\n\r\n")) {
		return nil
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	for _, v := range msg.Header {
		if len(v) != 1 {
			return nil
		}
	}
	return msg.Header
}

func aliAddress(value string) string {
	p := mail.AddressParser{WordDecoder: &mime.WordDecoder{CharsetReader: charset.NewReaderLabel}}
	a, err := p.Parse(value)
	if err != nil {
		return ""
	}
	return strings.ToLower(a.Address)
}

// Only ask for provider routing headers on messages already matching the
// exact AliMail system sender, ID domain and MIME type.
func aliNoticeCandidate(raw []byte) bool {
	return aliNoticeIdentity(aliHeader(raw))
}

func aliNoticeIdentity(h mail.Header) bool {
	for _, key := range []string{"From", "Message-Id", "Subject", "Content-Type"} {
		if len(h[key]) != 1 {
			return false
		}
	}
	if aliAddress(h.Get("From")) != aliNoticeSender {
		return false
	}
	for _, key := range automatedFields {
		if len(h[textproto.CanonicalMIMEHeaderKey(key)]) != 0 {
			return false
		}
	}
	for _, key := range []string{"Return-Path", "In-Reply-To", "References", "Original-Message-Id"} {
		if len(h[key]) != 0 {
			return false
		}
	}
	id := h.Get("Message-ID")
	if !ValidAmandaMessageID(id) || !strings.HasSuffix(id, "@mailsupport.aliyun.com>") {
		return false
	}
	media, _, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil || media != "multipart/mixed" {
		return false
	}
	subject, err := (&mime.WordDecoder{CharsetReader: charset.NewReaderLabel}).DecodeHeader(h.Get("Subject"))
	return err == nil && strings.HasSuffix(strings.TrimSpace(subject), "退信")
}

// AliMail's HEADER.FIELDS silently drops the proprietary X-Aliyun headers.
// Only an exact first-pass candidate earns a bounded read of the outer
// header. Ignore repeated unrelated fields, never duplicate proof fields.
func aliRouting(raw []byte) bool {
	if len(raw) >= maxHeaderBytes || !bytes.HasSuffix(raw, []byte("\r\n\r\n")) {
		return false
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return false
	}
	h := msg.Header
	if !aliNoticeIdentity(h) {
		return false
	}
	for _, key := range aliReportFields {
		if len(h[textproto.CanonicalMIMEHeaderKey(key)]) != 1 {
			return false
		}
	}
	route := h.Get("Received")
	return aliAddress(h.Get("To")) == AmandaEmail && h.Get("X-Aliyun-Bounce") == "1" &&
		aliOriginalCode.MatchString(h.Get("X-Aliyun-Bounce-Original-Mail")) &&
		h.Get("X-Aliyun-Srvtype") == "1" && h.Get("X-Aliyun-Sitetype") == "1" &&
		h.Get("X-Aliyun-Sitename") == "free.net.cn" && strings.HasPrefix(route, "from WS-web ("+aliNoticeSender+"[")
}

func readAliReports(c *imapclient.Client, ids imap.UIDSet, lookup AmandaReceiptLookup) ([]AmandaDeliveryReport, error) {
	uids, _ := ids.Nums()
	headers, err := readSections(c, ids, &imap.FetchItemBodySection{Peek: true, Specifier: imap.PartSpecifierHeader, Partial: &imap.SectionPartial{Size: maxHeaderBytes}})
	if err != nil || len(headers) != len(uids) {
		return nil, ErrTransport
	}
	var official imap.UIDSet
	for uid, raw := range headers {
		if !ids.Contains(uid) {
			return nil, ErrTransport
		}
		if aliRouting(raw) {
			official.AddNum(uid)
		}
	}
	if len(official) == 0 {
		return nil, nil
	}
	return readAliParts(c, official, lookup)
}

// The IMAP provider stores the original as a base64 .eml attachment rather
// than an RFC822 envelope. Fetch only a small prefix, parse until Message-ID
// and discard it. No attachment, URL, diagnostic or original is persisted.
const aliOriginalLimit = 1536

func aliOriginal(raw []byte) (ref, recipient string) {
	if len(raw) == 0 || len(raw) > aliOriginalLimit {
		return "", ""
	}
	scanner := bufio.NewScanner(base64.NewDecoder(base64.StdEncoding, bytes.NewReader(raw)))
	var h bytes.Buffer
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			break
		}
		h.Write(line)
		h.WriteString("\r\n")
		if !bytes.HasPrefix(line, []byte("Message-ID: ")) {
			continue
		}
		h.WriteString("\r\n")
		header := aliHeader(h.Bytes())
		if aliAddress(header.Get("From")) != AmandaEmail || aliAddress(header.Get("Reply-To")) != AmandaEmail || header.Get("Cc") != "" || header.Get("Bcc") != "" {
			return "", ""
		}
		recipient = aliAddress(header.Get("To"))
		id, ok := strings.CutSuffix(header.Get("Message-ID"), "@"+Domain+">")
		if !ok || !strings.HasPrefix(id, "<") || !referencePattern.MatchString(id[1:]) || !ValidAmandaRecipient(recipient) {
			return "", ""
		}
		return id[1:], recipient
	}
	return "", ""
}

func aliParts(bs imap.BodyStructure) *imap.BodyStructureSinglePart {
	b, ok := bs.(*imap.BodyStructureMultiPart)
	if !ok || b.MediaType() != "multipart/mixed" || len(b.Children) != 2 || b.Disposition() != nil {
		return nil
	}
	alt, ok := b.Children[0].(*imap.BodyStructureMultiPart)
	if !ok || alt.MediaType() != "multipart/alternative" || len(alt.Children) != 2 || alt.Disposition() != nil {
		return nil
	}
	text, ok := alt.Children[0].(*imap.BodyStructureSinglePart)
	if !ok || text.MediaType() != "text/plain" || !strings.EqualFold(text.Encoding, "base64") || !strings.EqualFold(text.Params["charset"], "utf-8") || text.Size == 0 || text.Size >= maxHeaderBytes || text.Filename() != "" || text.Disposition() != nil || alt.Children[1].MediaType() != "text/html" {
		return nil
	}
	original, ok := b.Children[1].(*imap.BodyStructureSinglePart)
	if !ok || original.MediaType() != "application/octet-stream" || !strings.EqualFold(original.Encoding, "base64") || original.Disposition() == nil || !strings.EqualFold(original.Disposition().Value, "attachment") || !strings.HasSuffix(strings.ToLower(original.Filename()), ".eml") {
		return nil
	}
	return text
}

func readAliParts(c *imapclient.Client, ids imap.UIDSet, lookup AmandaReceiptLookup) ([]AmandaDeliveryReport, error) {
	uids, _ := ids.Nums()
	meta, err := c.Fetch(ids, &imap.FetchOptions{BodyStructure: &imap.FetchItemBodyStructure{Extended: true}}).Collect()
	if err != nil || len(meta) != len(uids) {
		return nil, ErrTransport
	}
	var originals, validated imap.UIDSet
	parts := make(map[imap.UID]*imap.BodyStructureSinglePart)
	for _, m := range meta {
		if !ids.Contains(m.UID) || parts[m.UID] != nil {
			return nil, ErrTransport
		}
		if part := aliParts(m.BodyStructure); part != nil {
			originals.AddNum(m.UID)
			parts[m.UID] = part
		}
	}
	if len(parts) == 0 {
		return nil, nil
	}
	prefixes, err := readSections(c, originals, &imap.FetchItemBodySection{Peek: true, Part: []int{2}, Partial: &imap.SectionPartial{Size: aliOriginalLimit}})
	if err != nil || len(prefixes) != len(parts) {
		return nil, ErrTransport
	}
	approved := make(map[imap.UID]AmandaDeliveryReport)
	for uid, prefix := range prefixes {
		if !originals.Contains(uid) {
			return nil, ErrTransport
		}
		ref, to := aliOriginal(prefix)
		clear(prefix)
		if ref == "" {
			continue
		}
		recipient, err := lookup(ref)
		if err != nil {
			return nil, err
		}
		if strings.EqualFold(to, recipient) {
			validated.AddNum(uid)
			approved[uid] = AmandaDeliveryReport{UID: uint32(uid), Reference: ref, Recipient: to}
		}
	}
	if len(approved) == 0 {
		return nil, nil
	}
	blocks, err := readSections(c, validated, &imap.FetchItemBodySection{Peek: true, Part: []int{1, 1}, Partial: &imap.SectionPartial{Size: maxHeaderBytes}})
	if err != nil || len(blocks) != len(approved) {
		return nil, ErrTransport
	}
	var result []AmandaDeliveryReport
	for _, uid := range uids {
		r, ok := approved[uid]
		if !ok {
			continue
		}
		raw := blocks[uid]
		if len(raw) != int(parts[uid].Size) {
			return nil, ErrTransport
		}
		r.Kind, r.Reason = aliDiagnostic(decodeReply(raw, parts[uid]), r.Recipient)
		clear(raw)
		if r.ValidClassification() {
			result = append(result, r)
		}
	}
	return result, nil
}

var (
	aliNoticeTo     = regexp.MustCompile(`(?m)^[ \t]*无法发送到[ \t]+([^\n]+)$`)
	aliNoticeReply  = regexp.MustCompile(`(?m)^[ \t]*系统应答[ \t]*[:：]([^\n]+)$`)
	aliNoticeReason = regexp.MustCompile(`(?m)^[ \t]*退信原因[ \t]*[:：]([^\n]+)$`)
	aliBadAddress   = regexp.MustCompile(`(?i)\b(?:550[ \t]+5\.1\.1|552\b[^\n]*\bmailbox[ \t]+not[ \t]+found)\b`)
	aliUncertain    = regexp.MustCompile(`(?i)\b(?:denied|blocked|disabled|quota|full|temporary|policy|spam|5\.[47]\.\d+)\b`)
)

func aliField(pattern *regexp.Regexp, text string) string {
	matches := pattern.FindAllStringSubmatch(text, 2)
	if len(matches) != 1 {
		return ""
	}
	return strings.TrimSpace(matches[0][1])
}

func aliDiagnostic(text, recipient string) (string, string) {
	target := aliField(aliNoticeTo, text)
	response := aliField(aliNoticeReply, text)
	reason := aliField(aliNoticeReason, text)
	if !ValidAmandaRecipient(recipient) || !strings.EqualFold(target, recipient) || response == "" || reason == "" {
		return "", ""
	}
	if code := aliPolicyCode(response); code != "" {
		return "policy_rejection", code
	}
	// AliMail may label access denied as a missing mailbox. Do not turn
	// ambiguous refusals into a global suppression on the Chinese hint alone.
	if !aliUncertain.MatchString(response) && strings.Contains(reason, "不存在") {
		if strings.Contains(reason, "域名") && strings.Contains(reason, "收件方") {
			return "hard_bounce", "invalid_domain"
		}
		if aliBadAddress.MatchString(response) && (strings.Contains(reason, "收件人") || strings.Contains(reason, "地址")) {
			return "hard_bounce", "invalid_address"
		}
	}
	return "soft_bounce", "needs_review"
}
