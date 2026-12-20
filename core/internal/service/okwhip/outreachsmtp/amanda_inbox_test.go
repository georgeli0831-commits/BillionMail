package outreachsmtp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"net"
	"net/mail"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

const (
	customerID      = "<abc+1_2.44=9@kitchen.example>"
	customerHeaders = "Message-ID: " + customerID + "\r\nSubject: =?UTF-8?Q?Re=3A_product?=\r\n" + directReply
)

func TestAmandaThreadHeaders(t *testing.T) {
	m := amandaFixture(t)
	m.InReplyTo = customerID
	m.References = replyID + " " + customerID
	raw, err := renderEnvelope(m, true)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil || msg.Header.Get("In-Reply-To") != customerID || msg.Header.Get("References") != m.References ||
		msg.Header.Get("Message-ID") != "<"+m.Reference+"@"+Domain+">" || msg.Header.Get("List-Unsubscribe") == "" {
		t.Fatal("missing or altered thread and envelope headers")
	}
	m.AutoReply = true
	auto, e := renderEnvelope(m, true)
	if e != nil || !bytes.Contains(auto, []byte("Auto-Submitted: auto-replied\r\n")) || msg.Header.Get("Auto-Submitted") != "" {
		t.Fatal("automatic marker missing or leaked to manual reply")
	}
	m.AutoReply = false
	if _, err = renderEnvelope(m, false); err != ErrMessage {
		t.Fatal("ordinary route accepted Amanda headers")
	}
	bad := [][2]string{
		{"", m.References}, {customerID, ""}, {customerID, "<other@outside.example> " + customerID},
		{customerID, m.References + " " + customerID}, {customerID, replyID + "  " + customerID},
		{customerID, replyID + " <other@kitchen.example>"}, {customerID, m.References + "\r\nBcc: x@other.example"},
	}
	for _, id := range []string{replyID, "<a@b.example>\r\nBcc: other@kitchen.example", customerID + "\n", "raw@kitchen.example", "<missing>", "<a b@kitchen.example>", customerID + customerID, "<" + strings.Repeat("a", 254) + "@kitchen.example>"} {
		if ValidAmandaMessageID(id) {
			t.Fatal("invalid id accepted")
		}
		bad = append(bad, [2]string{id, replyID + " " + id})
	}
	for _, pair := range bad {
		m.InReplyTo, m.References = pair[0], pair[1]
		if err := SendAmanda(context.Background(), func(context.Context, string, string) (net.Conn, error) {
			t.Fatal("invalid headers reached SMTP")
			return nil, nil
		}, m); err != ErrMessage {
			t.Fatal("expected refusal before dialing")
		}
	}
}

func TestAmandaAliHeaderSubset(t *testing.T) {
	req := imap.FetchItemBodySection{Peek: true, Specifier: imap.PartSpecifierHeader, HeaderFields: []string{"From", "In-Reply-To", "References", "Auto-Submitted", "Message-ID", "Subject"}, Partial: &imap.SectionPartial{Size: maxHeaderBytes}}
	response := req
	response.HeaderFields = []string{"MESSAGE-ID", "From", "Subject", "References", "In-Reply-To"}
	match := func() bool { return matchingSection(imapclient.FetchItemDataBodySection{Section: &response}, &req) }
	if !match() {
		t.Fatal("AliMail returned only present fields")
	}
	for _, fields := range [][]string{nil, {"From", "From"}, {"From", "To"}, {"Bcc"}} {
		response.HeaderFields = fields
		if match() {
			t.Fatal("unexpected fields accepted")
		}
	}
	response.HeaderFields = []string{"From"}
	response.Partial = &imap.SectionPartial{Offset: 1}
	if match() {
		t.Fatal("changed offset")
	}
	response.Partial = req.Partial
	response.Part = []int{1}
	if match() {
		t.Fatal("changed part")
	}
	response.Part = nil
	response.Specifier = imap.PartSpecifierText
	if match() {
		t.Fatal("body instead of headers")
	}
}

type aliFetchSink struct {
	net.Conn
	got   []byte
	limit int
	fail  error
}

func (s *aliFetchSink) Write(p []byte) (int, error) {
	s.got = bytes.Clone(p)
	if s.fail != nil {
		return 0, s.fail
	}
	if s.limit > 0 && s.limit < len(p) {
		return s.limit, nil
	}
	return len(p), nil
}

func TestAliHeaderConnWritesOnlyExactPeek(t *testing.T) {
	for _, name := range amandaHeaderFields {
		if strings.Trim(name, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ-") != "" {
			t.Fatal("not an IMAP atom")
		}
	}
	prefix := "T42 FETCH 7 (UID BODY.PEEK[HEADER.FIELDS ("
	request := prefix + string(amandaQuotedFields)
	normalized := prefix + string(amandaAtomFields)
	for _, tc := range []struct{ in, expected string }{
		{request, normalized},
		{strings.Replace(request, "7 ", "7:56 ", 1), strings.Replace(normalized, "7 ", "7:56 ", 1)},
		{"T3 LOGIN " + string(amandaQuotedFields), ""},
		{"T1 NOOP\r\n" + request, ""},
		{strings.Replace(request, "From", "Other", 1), ""},
		{strings.Replace(request, ".PEEK", "", 1), ""},
		{strings.Replace(request, "0.8192", "0.42", 1), ""},
		{request[:len(request)-1], ""},
		{"T8 UID FETCH 14 (UID BODY.PEEK[1]<0.32768>)\r\n", ""},
	} {
		if tc.expected == "" {
			tc.expected = tc.in
		}
		sink := &aliFetchSink{}
		buf := []byte(tc.in)
		n, err := (aliHeaderConn{sink}).Write(buf)
		if err != nil || n != len(buf) || string(sink.got) != tc.expected || string(buf) != tc.in {
			t.Fatal("unexpected command translation")
		}
	}
	for _, s := range []*aliFetchSink{{limit: 3}, {fail: net.ErrClosed}} {
		n, err := (aliHeaderConn{s}).Write([]byte(request))
		if n != 0 || err == nil || (s.fail != nil && err != s.fail) {
			t.Fatal("write failure hidden")
		}
	}
}

func TestAmandaInboundHeader(t *testing.T) {
	got, ok := parseAmandaHeader([]byte(customerHeaders))
	if !ok || got.Reference != replyRef || got.Sender != "buyer@kitchen.example" || got.MessageID != customerID || got.Subject != "Re: product" {
		t.Fatal("legitimate reply not recognized")
	}
	if strings.Contains(fmt.Sprintf("%v %#v", got, got), "buyer") {
		t.Fatal("inbound data printed in diagnostic")
	}
	for _, prefix := range []string{"Auto-Submitted: auto-replied", "X-Autoreply: yes", "X-Forwarded-To: another@example.org",
		"Resent-From: alias@example.org", "List-ID: something", "Precedence: bulk", "Message-ID: <other@kitchen.example>", "Return-Path: <>"} {
		if _, ok := parseAmandaHeader([]byte(prefix + "\r\n" + customerHeaders)); ok {
			t.Fatalf("accepted %s", prefix)
		}
	}
	for _, raw := range []string{strings.Replace(customerHeaders, customerID, "bad", 1), directReply, strings.Replace(customerHeaders, "=?UTF-8?Q?Re=3A_product?=", "Fwd: product", 1)} {
		if _, ok := parseAmandaHeader([]byte(raw)); ok {
			t.Fatal("accepted a forward or missing/invalid message id")
		}
	}
}

func TestAmandaBodyParts(t *testing.T) {
	plain := &imap.BodyStructureSinglePart{Type: "text", Subtype: "plain", Encoding: "quoted-printable"}
	rich := &imap.BodyStructureSinglePart{Type: "text", Subtype: "html", Encoding: "base64"}
	attachment := &imap.BodyStructureSinglePart{Type: "text", Subtype: "plain", Extended: &imap.BodyStructureSinglePartExt{Disposition: &imap.BodyStructureDisposition{Value: "attachment"}}}
	file := &imap.BodyStructureSinglePart{Type: "text", Subtype: "plain", Params: map[string]string{"name": "notes.txt"}}
	attachedMultipart := &imap.BodyStructureMultiPart{Subtype: "mixed", Children: []imap.BodyStructure{plain}, Extended: &imap.BodyStructureMultiPartExt{Disposition: &imap.BodyStructureDisposition{Value: "attachment"}}}
	body := &imap.BodyStructureMultiPart{Subtype: "mixed", Children: []imap.BodyStructure{
		attachment, file, attachedMultipart, &imap.BodyStructureMultiPart{Subtype: "alternative", Children: []imap.BodyStructure{rich, plain}},
	}}
	path, part := replyPart(body)
	if !slices.Equal(path, []int{4, 2}) || part != plain {
		t.Fatal("wrong body part, potentially an attachment")
	}
	if _, part = replyPart(attachment); part != nil {
		t.Fatal("text attachment selected")
	}
	if got := decodeReply([]byte("Re=3A =E4=BD=A0=E5=A5=BD\r\n"+u2Prefix+"secret"), plain); got != "Re: 你好" {
		t.Fatal("quoted printable or unsubscribe token filtering")
	}
	raw := "<head><title>hidden</title></head><p>hello &amp; welcome</p><style>hidden</style><img src='https://unrelated.example/x'><script>alert(1)</script>"
	if got := decodeReply([]byte(base64.StdEncoding.EncodeToString([]byte(raw))), rich); got != "hello & welcome" {
		t.Fatalf("unexpected HTML conversion: %q", got)
	}
	plain.Encoding = "7BIT"
	if got := decodeReply([]byte(strings.Repeat("x", maxReplyBytes)), plain); len(got) != maxReplyChars {
		t.Fatal("reply text size bound missing")
	}
	if got := decodeReply([]byte(strings.Repeat("x", maxReplyBytes+1)), plain); got != "" {
		t.Fatal("oversized part accepted")
	}
}

// Local TLS only. The fixture includes an automatic response and an unrelated
// sender quoting the right id. Neither may trigger even a BODYSTRUCTURE query.
func amandaMailboxFixture(raw net.Conn, cert tls.Certificate) string {
	defer raw.Close()
	_ = raw.SetDeadline(time.Now().Add(6 * time.Second))
	server := tls.Server(raw, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12, MaxVersion: tls.VersionTLS12})
	if server.Handshake() != nil || server.ConnectionState().ServerName != aliIMAPHost {
		return "tls"
	}
	reader := bufio.NewReader(server)
	send := func(line string, args ...any) { _, _ = fmt.Fprintf(server, line+"\r\n", args...) }
	send("* OK [CAPABILITY IMAP4rev1] synthetic")
	for step := 0; step < 7; step++ {
		line, err := reader.ReadString('\n')
		if err != nil {
			return fmt.Sprintf("disconnected %d", step)
		}
		tag, command, _ := strings.Cut(strings.TrimSuffix(line, "\r\n"), " ")
		switch step {
		case 0:
			if command != fmt.Sprintf("LOGIN %q %q", AmandaEmail, testPassword) {
				return "login"
			}
			send("%s OK [CAPABILITY IMAP4rev1] authenticated", tag)
		case 1:
			if command != "EXAMINE INBOX" {
				return "not read only"
			}
			send("* 80 EXISTS")
			send("* OK [UIDVALIDITY 7] stable")
			send("%s OK [READ-ONLY] selected", tag)
		case 2:
			if command != "UID SEARCH UID 100:*" {
				return "search"
			}
			send("* SEARCH 100 101 102")
			send("%s OK search", tag)
		case 3:
			fields := strings.Join(amandaHeaderFields, " ")
			if command != "UID FETCH 100:102 (UID BODY.PEEK[HEADER.FIELDS ("+fields+")]<0.8192>)" {
				return "headers"
			}
			for i, data := range []string{
				"Auto-Submitted: auto-replied\r\n" + customerHeaders,
				customerHeaders,
				strings.Replace(customerHeaders, "BUYER@", "OTHER@", 1),
			} {
				actual := fields
				if i == 1 {
					actual = "From In-Reply-To Message-ID Subject"
				}
				send("* %d FETCH (UID %d BODY[HEADER.FIELDS (%s)]<0> {%d}\r\n%s)", 31+i, 100+i, actual, len(data), data)
			}
			send("%s OK headers", tag)
		case 4:
			if command != "UID FETCH 101 (UID INTERNALDATE BODYSTRUCTURE)" && command != "UID FETCH 101 (UID BODYSTRUCTURE INTERNALDATE)" {
				return "unexpected structure lookup"
			}
			send("* 32 FETCH (UID 101 INTERNALDATE \"19-Dec-2026 10:00:00 +0800\" BODYSTRUCTURE (\"TEXT\" \"PLAIN\" (\"CHARSET\" \"UTF-8\") NIL NIL \"7BIT\" 10 1 NIL NIL NIL NIL))")
			send("%s OK meta", tag)
		case 5:
			if command != "UID FETCH 101 (UID BODY.PEEK[1]<0.32768>)" {
				return "unexpected body lookup"
			}
			// Simulate an expunge: same UID, different sequence number.
			send("* 31 FETCH (UID 101 BODY[1]<0> {10}\r\nThank you!)")
			send("%s OK body", tag)
		case 6:
			if command != "LOGOUT" {
				return "retry or write"
			}
			send("* BYE done")
			send("%s OK done", tag)
		}
	}
	return "ok"
}

func TestAmandaInboxReadOnlyUIDScope(t *testing.T) {
	m := amandaFixture(t)
	cert, roots := fixtureCertificate(t, aliIMAPHost)
	trace := make(chan string, 1)
	calls := 0
	dial := func(_ context.Context, network, target string) (net.Conn, error) {
		calls++
		if calls != 1 || network != "tcp" || target != "imap.qiye.aliyun.com:993" {
			t.Fatal("unexpected target")
		}
		c, s := net.Pipe()
		go func() { trace <- amandaMailboxFixture(s, cert) }()
		return c, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	cursor := AmandaCursor{UIDValidity: 7, LastUID: 99}
	if _, err := ReadAmandaReplies(ctx, dial, m.Credential, cursor, nil); err != ErrDisabled || calls != 0 {
		t.Fatal("matched receipt callback must be mandatory")
	}
	checked := 0
	scan, err := readAmandaReplies(ctx, dial, m.Credential, cursor, func(ref string) (string, error) {
		checked++
		if ref != replyRef {
			return "", nil
		}
		return "buyer@kitchen.example", nil
	}, roots)
	replies, scanned := scan.Replies, scan.Scanned
	if calls != 1 {
		t.Fatal("missing IMAP dial")
	}
	observation := <-trace
	if err != nil || scan.Cursor.LastUID != 102 || scan.Unmatched != 2 || scanned != 3 || checked != 2 || len(replies) != 1 || observation != "ok" {
		t.Fatalf("scan=%d matched=%d count=%d observation=%s err=%v", scanned, checked, len(replies), observation, err)
	}
	r := replies[0]
	if r.Reference != replyRef || r.Subject != "Re: product" || r.MessageID != customerID || r.Sender != "buyer@kitchen.example" || r.Body != "Thank you!" || r.ReceivedAt != time.Date(2026, 12, 19, 2, 0, 0, 0, time.UTC).Unix() {
		t.Fatal("wrong message or date")
	}
}

func TestAmandaSupplementThread(t *testing.T) {
	if !validAmandaThread(replyID, replyID) {
		t.Fatal("missing reviewed root")
	}
	for _, id := range []string{customerID, strings.Replace(replyID, Domain, "elsewhere.example", 1), replyID + " " + replyID, replyID + "\r\nBcc: other@example.org", replyID + " ", strings.Replace(replyID, "ws-", "ws-x", 1)} {
		if validAmandaThread(id, id) {
			t.Fatal("invalid supplement root")
		}
	}
}
