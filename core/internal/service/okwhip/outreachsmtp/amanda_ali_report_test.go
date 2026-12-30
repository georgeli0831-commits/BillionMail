package outreachsmtp

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"mime"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

const (
	aliTestRouting  = "To: " + AmandaEmail + "\r\nReceived: from WS-web (" + aliNoticeSender + "[192.0.2.5] foo:0) mail\r\nX-Aliyun-Bounce: 1\r\nX-Aliyun-Bounce-Original-Mail: 12345678876543211234567887654321\r\nX-Aliyun-Srvtype: 1\r\nX-Aliyun-Sitetype: 1\r\nX-Aliyun-Sitename: free.net.cn\r\n\r\n"
	aliBuyer        = "buyer@kitchen.example"
	aliOriginalTest = "From: Amanda <" + AmandaEmail + ">\r\nReply-To: " + AmandaEmail + "\r\nTo: " + aliBuyer + "\r\nSubject: question\r\nDate: Mon, 21 Dec 2026 20:00:00 +0000\r\nMessage-ID: " + replyID + "\r\nList-Unsubscribe: <https://example.invalid/token>\r\n\r\nbody"
)

func aliTestNotice() string {
	return "From: " + mime.BEncoding.Encode("utf-8", "阿里邮箱") + " <" + aliNoticeSender + ">\r\nMessage-ID: <abc123@mailsupport.aliyun.com>\r\nSubject: " + mime.BEncoding.Encode("utf-8", "来自系统的退信") + "\r\nContent-Type: multipart/mixed; boundary=message\r\n\r\n"
}
func aliTestFullHeader() string {
	return strings.TrimSuffix(aliTestNotice(), "\r\n") + aliTestRouting
}

func aliTestText(code, reason string) string {
	return "通知：\r\n\t发件人 : " + AmandaEmail + "\r\n\t主题 : 测试\r\n\r\n无法发送到 " + aliBuyer + "\r\n\t系统应答: " + code + "\r\n\t退信原因: " + reason + "。\r\n\t解决建议: 请核对。\r\n"
}

func TestAmandaAliNoticeIdentification(t *testing.T) {
	notice := aliTestNotice()
	if !aliNoticeCandidate([]byte(notice)) || !aliRouting([]byte(aliTestFullHeader())) {
		t.Fatal("allowed notice rejected")
	}
	for _, bad := range []string{
		customerHeaders, dsnHeader,
		"Return-Path: <>\r\n" + notice,
		"In-Reply-To: " + replyID + "\r\n" + notice,
		strings.Replace(notice, aliNoticeSender, "no-reply@mailsupport.aliyun.com.fake.example", 1),
		strings.Replace(notice, "abc123@mailsupport.aliyun.com", "abc@outside.example", 1),
		strings.Replace(notice, "mixed", "report", 1),
		"X-Forwarded-To: " + AmandaEmail + "\r\n" + notice,
	} {
		if aliNoticeCandidate([]byte(bad)) {
			t.Fatal("untrusted notice selected")
		}
	}
	if !aliRouting([]byte("X-Info: one\r\nX-Info: two\r\n" + aliTestFullHeader())) {
		t.Fatal("unrelated duplicate rejected")
	}
	for _, bad := range []string{
		"Return-Path: <outside@example.org>\r\n" + aliTestFullHeader(),
		"X-Forwarded-To: " + AmandaEmail + "\r\n" + aliTestFullHeader(),
		"X-Aliyun-Bounce: 1\r\n" + aliTestFullHeader(),
		"Received: other\r\n" + aliTestFullHeader(),
		strings.Replace(aliTestFullHeader(), "WS-web", "localhost", 1),
		strings.Replace(aliTestFullHeader(), AmandaEmail, aliBuyer, 1),
		strings.Replace(aliTestFullHeader(), "Bounce: 1", "Bounce: 0", 1),
		strings.Replace(aliTestFullHeader(), "free.net.cn", "other.example", 1),
		strings.Replace(aliTestFullHeader(), "12345678", "not-an-id", 1),
	} {
		if aliRouting([]byte(bad)) {
			t.Fatal("untrusted route selected")
		}
	}
	for _, bad := range []string{
		strings.Replace(aliOriginalTest, AmandaEmail, "other@example.org", 1),
		strings.Replace(aliOriginalTest, "To: "+aliBuyer, "To: "+aliBuyer+", more@other.example", 1),
		strings.Replace(aliOriginalTest, replyID, customerID, 1),
		strings.Replace(aliOriginalTest, "Message-ID:", "\r\nMessage-ID:", 1),
		"To: another@kitchen.example\r\n" + aliOriginalTest,
	} {
		if ref, _ := aliOriginal([]byte(base64.StdEncoding.EncodeToString([]byte(bad)))); ref != "" {
			t.Fatal("untrusted original selected")
		}
	}
}

func TestAmandaAliClassifications(t *testing.T) {
	for _, tc := range []struct{ code, reason, kind, detail string }{
		{"554 ESO_FRECTRL: limit", "收件人不存在", "policy_rejection", "ali_frequency"},
		{"554 ESO_LOCAL_SPAM: spam", "发送限制", "policy_rejection", "ali_spam"},
		{"554 <ESO_FRECTRL@example.invalid>", "拒绝接收", "soft_bounce", "needs_review"},
		{"550 5.1.1 <buyer+ESO_LOCAL_SPAM@example.invalid>", "收件人地址不存在", "hard_bounce", "invalid_address"},
		{"554 ESO_LOCAL_SPAM:<ESO_FRECTRL@example.invalid>", "发送限制", "policy_rejection", "ali_spam"},
		{"554 ESO_LOCAL_SPAM@example.invalid，ESO_FRECTRL", "发送限制", "policy_rejection", "ali_frequency"},
		{"550 5.1.1 User unknown", "收件人地址不存在", "hard_bounce", "invalid_address"},
		{"552 mailbox not found", "收件人不存在", "hard_bounce", "invalid_address"},
		{"Domain does not exist", "收件方域名不存在", "hard_bounce", "invalid_domain"},
		{"550 5.4.1 Access denied", "收件人地址不存在", "soft_bounce", "needs_review"},
		{"552 mailbox full", "收件人不存在", "soft_bounce", "needs_review"},
		{"550 5.1.1 Access denied", "收件人不存在", "soft_bounce", "needs_review"},
		{"550 rejected", "收件人不存在", "soft_bounce", "needs_review"},
		{"450 temporary", "临时失败", "soft_bounce", "needs_review"},
	} {
		body := aliTestText(tc.code, tc.reason)
		kind, reason := aliDiagnostic(body, aliBuyer)
		if kind != tc.kind || reason != tc.detail {
			t.Errorf("%q got %s %s", tc.code, kind, reason)
		}
		if kind, _ := aliDiagnostic(body, "someone@example.org"); kind != "" {
			t.Fatal("wrong recipient accepted")
		}
		if kind, _ := aliDiagnostic(body+body, aliBuyer); kind != "" {
			t.Fatal("duplicate report accepted")
		}
	}
	for _, code := range []string{"ali_frequency", "ali_spam", "needs_review", "untrusted text"} {
		if (AmandaDeliveryReport{Kind: "hard_bounce", Reason: code}).ValidClassification() {
			t.Fatal("unsafe permanent failure")
		}
	}
}

// Real UID FETCH command sequence on a pipe. The unrelated message, forged
// relay and wrong customer must never reach a message-body request.
func TestAmandaAliReportsReadOnly(t *testing.T) {
	for _, reportsOnly := range []bool{true, false} {
		client, server := net.Pipe()
		_ = server.SetDeadline(time.Now().Add(5 * time.Second))
		done := make(chan error, 1)
		go func() { defer server.Close(); done <- aliTestServer(server) }()
		c := imapclient.New(aliHeaderConn{client}, nil)
		if err := c.WaitGreeting(); err != nil {
			t.Fatal(err)
		}
		got, err := scanAmandaPages(c, &imap.SelectData{UIDValidity: 9, NumMessages: 4}, AmandaCursor{}, func(ref string) (string, error) {
			if ref == replyRef {
				return aliBuyer, nil
			}
			return "someone@example.org", nil
		}, reportsOnly)
		c.Close()
		if e := <-done; e != nil {
			t.Fatal(e)
		}
		if err != nil || got.Scanned != 4 || len(got.Replies) != 0 || got.Cursor.LastUID != 14 || got.Unmatched != 3 || len(got.Reports) != 1 {
			t.Fatalf("count=%d unmatched=%d err=%v", len(got.Reports), got.Unmatched, err)
		}
		r := got.Reports[0]
		if r.UID != 12 || r.Reference != replyRef || r.Recipient != aliBuyer || r.Kind != "policy_rejection" || r.Reason != "ali_frequency" {
			t.Fatal("wrong receipt")
		}
		if strings.Contains(fmt.Sprintf("%+v %#v", r, r), aliBuyer) {
			t.Fatal("recipient exposed")
		}
	}
}

func aliTestServer(conn net.Conn) error {
	reader := bufio.NewReader(conn)
	send := func(line string, a ...any) { fmt.Fprintf(conn, line+"\r\n", a...) }
	send("* PREAUTH [CAPABILITY IMAP4rev1] synthetic")
	section := func(uid int, field, payload string) {
		send("* %d FETCH (UID %d BODY[%s]<0> {%d}\r\n%s)", uid-10, uid, field, len(payload), payload)
	}
	head := "HEADER.FIELDS (" + strings.Join(amandaHeaderFields, " ") + ")"
	route := "HEADER"
	body := base64.StdEncoding.EncodeToString([]byte(aliTestText("554 ESO_FRECTRL", "频率限制")))
	for step, want := range []string{
		"UID SEARCH UID 1:*",
		"UID FETCH 11:14 (UID BODY.PEEK[" + head + "]<0.8192>)",
		"UID FETCH 12:14 (UID BODY.PEEK[" + route + "]<0.8192>)",
		"UID FETCH 12:13 (UID BODYSTRUCTURE)",
		"UID FETCH 12:13 (UID BODY.PEEK[2]<0.1536>)",
		"UID FETCH 12 (UID BODY.PEEK[1.1]<0.8192>)",
	} {
		line, err := reader.ReadString('\n')
		if err != nil {
			return err
		}
		tag, cmd, _ := strings.Cut(strings.TrimSuffix(line, "\r\n"), " ")
		if cmd != want {
			return fmt.Errorf("step %d expected %q got %q", step, want, cmd)
		}
		switch step {
		case 0:
			send("* SEARCH 11 12 13 14")
		case 1:
			section(11, head, "From: someone@example.org\r\n\r\n")
			for uid := 12; uid <= 14; uid++ {
				section(uid, head, aliTestNotice())
			}
		case 2:
			section(12, route, aliTestFullHeader())
			section(13, route, aliTestFullHeader())
			section(14, route, "Received: relay\r\n"+aliTestFullHeader())
		case 3:
			for uid := 12; uid <= 13; uid++ {
				send(`* %d FETCH (UID %d BODYSTRUCTURE ((("TEXT" "PLAIN" ("CHARSET" "UTF-8") NIL NIL "BASE64" %d 6 NIL NIL NIL NIL)("TEXT" "HTML" NIL NIL NIL "BASE64" 1234 1 NIL NIL NIL NIL) "ALTERNATIVE" NIL NIL NIL NIL)("APPLICATION" "OCTET-STREAM" NIL NIL NIL "BASE64" 20000 NIL ("ATTACHMENT" ("FILENAME" "original.eml")) NIL NIL) "MIXED" NIL NIL NIL NIL))`, uid-10, uid, len(body))
			}
		case 4:
			for uid := 12; uid <= 13; uid++ {
				msg := aliOriginalTest
				if uid == 13 {
					msg = strings.Replace(msg, replyRef, "ws-"+strings.Repeat("a", 32), 1)
				}
				section(uid, "2", base64.StdEncoding.EncodeToString([]byte(msg + strings.Repeat("x", 2000)))[:aliOriginalLimit])
			}
		case 5:
			section(12, "1.1", body)
		}
		send("%s OK done", tag)
	}
	return nil
}
