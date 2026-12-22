package outreachsmtp

import (
	"bytes"
	"mime"
	"net/mail"
	"net/textproto"
	"regexp"
	"strings"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// Never expose raw diagnostic text, attached messages or returned headers.
type AmandaDeliveryReport struct {
	Reference, Recipient, Kind, Reason string
	UID                                uint32
}

func (AmandaDeliveryReport) String() string     { return "outreachsmtp.AmandaDeliveryReport{redacted}" }
func (r AmandaDeliveryReport) GoString() string { return r.String() }

// ValidClassification allows only the documented diagnostic categories. A
// provider block or an ambiguous diagnostic must never suppress an address.
func (r AmandaDeliveryReport) ValidClassification() bool {
	switch r.Kind {
	case "hard_bounce":
		return r.Reason == "" || r.Reason == "invalid_address" || r.Reason == "invalid_domain"
	case "soft_bounce":
		return r.Reason == "" || r.Reason == "needs_review"
	case "policy_rejection":
		return r.Reason == "" || r.Reason == "ali_frequency" || r.Reason == "ali_spam"
	}
	return false
}

func daemonSender(from string) bool {
	local, _, _ := strings.Cut(from, "@")
	return strings.EqualFold(local, "mailer-daemon") || strings.EqualFold(local, "postmaster")
}

// An arbitrary "undeliverable" subject must never cause a body request. Only
// inspect structured DSNs with a null reverse path, a daemon sender and a
// single unambiguous reference. The caller also checks an accepted receipt.
func reportReference(raw []byte) string {
	if len(raw) >= maxHeaderBytes || !bytes.HasSuffix(raw, []byte("\r\n\r\n")) {
		return ""
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return ""
	}
	h := msg.Header
	if len(h["Return-Path"]) != 1 || h.Get("Return-Path") != "<>" || len(h["From"]) != 1 || len(h["Content-Type"]) != 1 {
		return ""
	}
	for _, key := range automatedFields {
		if len(h[textproto.CanonicalMIMEHeaderKey(key)]) != 0 {
			return ""
		}
	}
	from, err := mail.ParseAddress(h.Get("From"))
	if err != nil || !validRecipient(from.Address) || !daemonSender(from.Address) {
		return ""
	}
	media, params, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil || media != "multipart/report" || !strings.EqualFold(params["report-type"], "delivery-status") {
		return ""
	}
	var ref string
	for _, key := range []string{"Original-Message-Id", "In-Reply-To", "References"} {
		if len(h[key]) == 0 {
			continue
		}
		ids := strings.Fields(h.Get(key))
		if len(h[key]) != 1 || len(ids) == 0 || (key != "References" && len(ids) != 1) {
			return ""
		}
		id := ids[len(ids)-1]
		v, ok := strings.CutSuffix(id, "@"+Domain+">")
		if !ok || !strings.HasPrefix(v, "<") || !referencePattern.MatchString(v[1:]) || (ref != "" && ref != v[1:]) {
			return ""
		}
		ref = v[1:]
	}
	return ref
}

// RFC 3464 uses part 2 for the machine-readable delivery status. Part 1 is
// free text and part 3 may contain an entire message. Neither is requested.
func readDeliveryReports(c *imapclient.Client, approved map[imap.UID]AmandaDeliveryReport) ([]AmandaDeliveryReport, error) {
	if len(approved) == 0 {
		return nil, nil
	}
	var ids, reports imap.UIDSet
	for uid := range approved {
		ids.AddNum(uid)
	}
	meta, err := c.Fetch(ids, &imap.FetchOptions{BodyStructure: &imap.FetchItemBodyStructure{Extended: true}}).Collect()
	if err != nil || len(meta) != len(approved) {
		return nil, ErrTransport
	}
	sizes := make(map[imap.UID]uint32)
	for _, m := range meta {
		if !ids.Contains(m.UID) {
			return nil, ErrTransport
		}
		b, ok := m.BodyStructure.(*imap.BodyStructureMultiPart)
		if !ok || b.MediaType() != "multipart/report" || len(b.Children) < 2 || len(b.Children) > 3 || b.Disposition() != nil {
			continue
		}
		part, ok := b.Children[1].(*imap.BodyStructureSinglePart)
		if !ok || part.MediaType() != "message/delivery-status" || part.Size == 0 || part.Size >= maxHeaderBytes || part.Filename() != "" || part.Disposition() != nil || !strings.EqualFold(part.Encoding, "7bit") {
			continue
		}
		reports.AddNum(m.UID)
		sizes[m.UID] = part.Size
	}
	if len(sizes) == 0 {
		return nil, nil
	}
	blocks, err := readSections(c, reports, &imap.FetchItemBodySection{Peek: true, Part: []int{2}, Partial: &imap.SectionPartial{Size: maxHeaderBytes}})
	if err != nil || len(blocks) != len(sizes) {
		return nil, ErrTransport
	}
	var result []AmandaDeliveryReport
	for uid, raw := range blocks {
		if !reports.Contains(uid) || len(raw) != int(sizes[uid]) {
			return nil, ErrTransport
		}
		r := approved[uid]
		if r.Kind = deliveryStatus(raw, r.Reference, r.Recipient); r.Kind != "" {
			result = append(result, r)
		}
	}
	return result, nil
}

var enhancedStatus = regexp.MustCompile(`^[45]\.[0-9]{1,3}\.[0-9]{1,3}$`)

// Require one and only one recipient block. Conflicting, incomplete, relayed,
// successful or forwarded reports cannot suppress the intended recipient.
func deliveryStatus(raw []byte, ref, recipient string) string {
	if !ValidAmandaRecipient(recipient) || !referencePattern.MatchString(ref) || len(raw) >= maxHeaderBytes {
		return ""
	}
	blocks := bytes.Split(bytes.TrimRight(raw, "\r\n"), []byte("\r\n\r\n"))
	if len(blocks) != 2 {
		return ""
	}
	read := func(b []byte) mail.Header {
		m, err := mail.ReadMessage(strings.NewReader(string(b) + "\r\n\r\n"))
		if err != nil {
			return nil
		}
		for _, v := range m.Header {
			if len(v) != 1 {
				return nil
			}
		}
		return m.Header
	}
	global, target := read(blocks[0]), read(blocks[1])
	if global.Get("Reporting-MTA") == "" || target == nil {
		return ""
	}
	if id := global.Get("Original-Message-ID"); id != "" && id != "<"+ref+"@"+Domain+">" {
		return ""
	}
	for _, field := range []string{"Final-Recipient", "Original-Recipient"} {
		value := target.Get(field)
		if value == "" && field == "Original-Recipient" {
			continue
		}
		kind, address, ok := strings.Cut(value, ";")
		if !ok || !strings.EqualFold(strings.TrimSpace(kind), "rfc822") || !strings.EqualFold(strings.TrimSpace(address), recipient) {
			return ""
		}
	}
	status := target.Get("Status")
	action := strings.ToLower(target.Get("Action"))
	if !enhancedStatus.MatchString(status) {
		return ""
	}
	if status[0] == '4' && (action == "delayed" || action == "failed") {
		return "soft_bounce"
	}
	if status[0] != '5' || action != "failed" {
		return ""
	}
	diagnostic := target.Get("Diagnostic-Code")
	if strings.HasPrefix(status, "5.7.") {
		return "policy_rejection"
	}
	if status == "5.1.1" {
		if diagnostic != "" {
			agent, detail, ok := strings.Cut(diagnostic, ";")
			fields := strings.Fields(detail)
			if !ok || !strings.EqualFold(agent, "smtp") || len(fields) < 2 || fields[0] != "550" || fields[1] != "5.1.1" {
				return ""
			}
		}
		return "hard_bounce"
	}
	return ""
}
