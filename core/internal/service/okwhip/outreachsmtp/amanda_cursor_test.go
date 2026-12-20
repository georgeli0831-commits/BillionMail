package outreachsmtp

import (
	"bufio"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

const (
	dsnHeader = "From: Mail Delivery System <MAILER-DAEMON@mx.kitchen.example>\r\nReturn-Path: <>\r\nContent-Type: multipart/report; report-type=delivery-status; boundary=box\r\nIn-Reply-To: " + replyID + "\r\n\r\n"
	dsnTarget = "Reporting-MTA: dns; mx.kitchen.example\r\n\r\nFinal-Recipient: rfc822; buyer@kitchen.example\r\n"
	dsnHard   = dsnTarget + "Action: failed\r\nStatus: 5.1.1\r\nDiagnostic-Code: smtp; 550 5.1.1 unknown address\r\n"
)

func TestAmandaMachineReports(t *testing.T) {
	if reportReference([]byte(dsnHeader)) != replyRef {
		t.Fatal("missing original reference")
	}
	for _, bad := range []string{
		customerHeaders, strings.Replace(dsnHeader, "<>", "<other@kitchen.example>", 1),
		strings.Replace(dsnHeader, "MAILER-DAEMON", "buyer", 1), strings.Replace(dsnHeader, "multipart/report", "multipart/mixed", 1),
		strings.Replace(dsnHeader, replyID, customerID, 1), "Original-Message-ID: " + customerID + "\r\n" + dsnHeader,
		"Resent-From: third@example.org\r\n" + dsnHeader,
	} {
		if reportReference([]byte(bad)) != "" {
			t.Fatal("unsafe DSN candidate")
		}
	}
	for _, tc := range []struct{ raw, want string }{
		{dsnHard, "hard_bounce"},
		{dsnTarget + "Action: delayed\r\nStatus: 4.7.0\r\nDiagnostic-Code: smtp; 454 4.7.0 deferred", "soft_bounce"},
		{dsnTarget + "Action: failed\r\nStatus: 5.7.1\r\nDiagnostic-Code: smtp; 554 5.7.1 policy", "policy_rejection"},
		{dsnTarget + "Action: failed\r\nStatus: 5.0.0", ""},
		{dsnTarget + "Action: delivered\r\nStatus: 2.0.0", ""},
		{dsnHard + "\r\nFinal-Recipient: rfc822; other@kitchen.example", ""},
		{dsnHard + "Original-Recipient: rfc822; other@kitchen.example", ""},
		{dsnHard + "Status: 5.1.1", ""},
		{strings.Replace(dsnHard, "550 5.1.1", "554 5.7.1", 1), ""},
		{strings.Replace(dsnHard, "buyer@", "other@", 1), ""},
		{strings.Replace(dsnHard, "failed", "delayed", 1), ""},
	} {
		if got := deliveryStatus([]byte(tc.raw), replyRef, "buyer@kitchen.example"); got != tc.want {
			t.Fatalf("status %q want %q", got, tc.want)
		}
	}
}

// Exercise actual UID SEARCH + bounded UID FETCH on an in-memory connection.
// The fixture refuses metadata or body requests for all unmatched messages.
// A second scan returns an old UID (IMAP's n:* edge case) and must not replay it.
func TestAmandaIncrementalBurst(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	_ = server.SetDeadline(time.Now().Add(6 * time.Second))
	trace := make(chan error, 1)
	go func() { trace <- burstServer(server) }()
	c := imapclient.New(aliHeaderConn{client}, nil)
	defer c.Close()
	if err := c.WaitGreeting(); err != nil {
		t.Fatal(err)
	}
	lookup := func(ref string) (string, error) {
		if ref == replyRef {
			return "buyer@kitchen.example", nil
		}
		return "", nil
	}
	box := &imap.SelectData{UIDValidity: 8, NumMessages: 1000}
	got, err := scanAmandaSince(c, box, AmandaCursor{UIDValidity: 8, LastUID: 1000}, lookup)
	if err != nil {
		select {
		case fail := <-trace:
			t.Fatal(err, fail)
		default:
			t.Fatal(err)
		}
	}
	if got.Scanned != 80 || got.Unmatched != 77 || got.More || got.Cursor.LastUID != 1080 || len(got.Replies) != 2 || len(got.Reports) != 1 || got.Reports[0].Kind != "hard_bounce" ||
		got.Replies[0].Body != "1001" || got.Replies[1].Body != "1080" {
		t.Fatalf("unexpected burst %+v", got)
	}
	next, err := scanAmandaSince(c, box, got.Cursor, lookup)
	if err != nil || next.Cursor != got.Cursor || next.Scanned != 0 {
		t.Fatalf("replayed old UID: %+v %v", next, err)
	}
	box.UIDValidity = 9
	box.NumMessages = 0
	reset, err := scanAmandaSince(c, box, got.Cursor, lookup)
	if err != nil || reset.Cursor.LastUID != 0 || reset.Cursor.UIDValidity != 9 {
		t.Fatal("old UID survived reset")
	}
	if err := <-trace; err != nil {
		t.Fatal(err)
	}
}

func burstServer(conn net.Conn) error {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	send := func(line string, args ...any) { _, _ = fmt.Fprintf(conn, line+"\r\n", args...) }
	send("* PREAUTH [CAPABILITY IMAP4rev1] synthetic")
	fields := strings.Join(amandaHeaderFields, " ")
	headerFetch := func(ids string) string {
		return "UID FETCH " + ids + " (UID BODY.PEEK[HEADER.FIELDS (" + fields + ")]<0.8192>)"
	}
	for step := 0; step < 10; step++ {
		line, err := reader.ReadString('\n')
		if err != nil {
			return err
		}
		tag, cmd, _ := strings.Cut(strings.TrimSuffix(line, "\r\n"), " ")
		unexpected := func() error { return fmt.Errorf("unexpected command at %d: %s", step, cmd) }
		switch step {
		case 0:
			if cmd != "UID SEARCH UID 1001:*" {
				return unexpected()
			}
			var search strings.Builder
			for n := 1001; n <= 1080; n++ {
				fmt.Fprintf(&search, " %d", n)
			}
			send("* SEARCH%s", search.String())
		case 1, 6:
			first, last := 1001, 1050
			if step == 6 {
				first, last = 1051, 1080
			}
			if cmd != headerFetch(fmt.Sprintf("%d:%d", first, last)) {
				return unexpected()
			}
			for n := first; n <= last; n++ {
				data := "From: other@kitchen.example\r\nSubject: private\r\n\r\n"
				switch n {
				case 1001, 1080:
					data = strings.Replace(customerHeaders, customerID, fmt.Sprintf("<buyer%d@kitchen.example>", n), 1)
				case 1002:
					data = "Auto-Submitted: auto-replied\r\n" + customerHeaders
				case 1003:
					data = strings.Replace(dsnHeader, replyRef, "ws-00000000000000000000000000000012", 1)
				case 1004:
					data = dsnHeader
				case 1005:
					data = strings.Replace(customerHeaders, "BUYER@", "OTHER@", 1)
				}
				send("* %d FETCH (UID %d BODY[HEADER.FIELDS (%s)]<0> {%d}\r\n%s)", n-1000, n, fields, len(data), data)
			}
		case 2:
			if cmd != "UID FETCH 1004 (UID BODYSTRUCTURE)" {
				return unexpected()
			}
			send(`* 4 FETCH (UID 1004 BODYSTRUCTURE (("TEXT" "PLAIN" NIL NIL NIL "7BIT" 20 1)("MESSAGE" "DELIVERY-STATUS" NIL NIL NIL "7BIT" %d) "REPORT" ("REPORT-TYPE" "delivery-status") NIL NIL NIL))`, len(dsnHard))
		case 3:
			if cmd != "UID FETCH 1004 (UID BODY.PEEK[2]<0.8192>)" {
				return unexpected()
			}
			send("* 4 FETCH (UID 1004 BODY[2]<0> {%d}\r\n%s)", len(dsnHard), dsnHard)
		case 4, 7:
			n := 1001
			if step == 7 {
				n = 1080
			}
			if strings.Replace(cmd, "BODYSTRUCTURE INTERNALDATE", "INTERNALDATE BODYSTRUCTURE", 1) != fmt.Sprintf("UID FETCH %d (UID INTERNALDATE BODYSTRUCTURE)", n) {
				return unexpected()
			}
			send(`* %d FETCH (UID %d INTERNALDATE "19-Dec-2026 10:00:00 +0800" BODYSTRUCTURE ("TEXT" "PLAIN" NIL NIL NIL "7BIT" 4 1 NIL NIL NIL NIL))`, n-1000, n)
		case 5, 8:
			n := 1001
			if step == 8 {
				n = 1080
			}
			if cmd != fmt.Sprintf("UID FETCH %d (UID BODY.PEEK[1]<0.32768>)", n) {
				return unexpected()
			}
			send("* %d FETCH (UID %d BODY[1]<0> {4}\r\n%d)", n-1000, n, n)
		case 9:
			if cmd != "UID SEARCH UID 1081:*" {
				return unexpected()
			}
			send("* SEARCH 1080")
		}
		send("%s OK done", tag)
	}
	return nil
}

// A full burst can exceed the historical 1 MiB relay budget. Exercise two
// pages of matched mail (including a subject-only opt-out) in one poll.
func TestAmandaEightyMatchedReplies(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	_ = server.SetDeadline(time.Now().Add(8 * time.Second))
	done := make(chan error, 1)
	go func() {
		defer server.Close()
		done <- matchedBurstServer(server)
	}()
	c := imapclient.New(aliHeaderConn{client}, nil)
	defer c.Close()
	if err := c.WaitGreeting(); err != nil {
		t.Fatal(err)
	}
	got, err := scanAmandaSince(c, &imap.SelectData{UIDValidity: 10, NumMessages: 180, UIDNext: 1181}, AmandaCursor{UIDValidity: 10, LastUID: 1100}, func(ref string) (string, error) {
		if ref != replyRef {
			t.Fatal("unexpected reference")
		}
		return "buyer@kitchen.example", nil
	})
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	if err != nil || got.Cursor.LastUID != 1180 || got.Unmatched != 0 || got.Scanned != 80 || len(got.Replies) != 80 {
		t.Fatalf("burst: %d replies %v", len(got.Replies), err)
	}
	for i, v := range got.Replies {
		if v.MessageID != fmt.Sprintf("<bulk%d@kitchen.example>", i+1101) {
			t.Fatal("lost arrival order")
		}
		if i == 79 {
			if v.Subject != "Unsubscribe" || v.Body != "" {
				t.Fatal("subject-only request lost")
			}
		} else if len(v.Body) != maxReplyChars {
			t.Fatal("reply not safely truncated")
		}
	}
}

func matchedBurstServer(conn net.Conn) error {
	reader := bufio.NewReader(conn)
	send := func(line string, args ...any) { _, _ = fmt.Fprintf(conn, line+"\r\n", args...) }
	send("* PREAUTH [CAPABILITY IMAP4rev1] synthetic")
	fields := strings.Join(amandaHeaderFields, " ")
	text := strings.Repeat("m", 20<<10)
	for step := 0; step < 7; step++ {
		line, err := reader.ReadString('\n')
		if err != nil {
			return err
		}
		tag, cmd, _ := strings.Cut(strings.TrimSuffix(line, "\r\n"), " ")
		first, last := 1101, 1150
		if step > 3 {
			first, last = 1151, 1180
		}
		base := fmt.Sprintf("UID FETCH %d:%d (UID ", first, last)
		if step == 0 {
			if cmd != "UID SEARCH UID 1101:*" {
				return fmt.Errorf("unexpected search %s", cmd)
			}
			var search strings.Builder
			for n := first; n <= 1180; n++ {
				fmt.Fprintf(&search, " %d", n)
			}
			send("* SEARCH%s", search.String())
		} else {
			want := base + []string{"BODY.PEEK[HEADER.FIELDS (" + fields + ")]<0.8192>)", "INTERNALDATE BODYSTRUCTURE)", "BODY.PEEK[1]<0.32768>)"}[(step-1)%3]
			if strings.Replace(cmd, "BODYSTRUCTURE INTERNALDATE", "INTERNALDATE BODYSTRUCTURE", 1) != want {
				return fmt.Errorf("unexpected fetch %s", cmd)
			}
			for n := last; n >= first; n-- {
				body, subject := text, "Re: test"
				if n == 1180 {
					body, subject = "", "Unsubscribe"
				}
				switch step {
				case 1, 4:
					h := fmt.Sprintf("Message-ID: <bulk%d@kitchen.example>\r\nSubject: %s\r\n%s", n, subject, directReply)
					send("* %d FETCH (UID %d BODY[HEADER.FIELDS (%s)]<0> {%d}\r\n%s)", n-1000, n, fields, len(h), h)
				case 2, 5:
					send(`* %d FETCH (UID %d INTERNALDATE "19-Dec-2026 10:00:00 +0800" BODYSTRUCTURE ("TEXT" "PLAIN" NIL NIL NIL "7BIT" %d 1 NIL NIL NIL NIL))`, n-1000, n, len(body))
				case 3, 6:
					send("* %d FETCH (UID %d BODY[1]<0> {%d}\r\n%s)", n-1000, n, len(body), body)
				}
			}
		}
		send("%s OK done", tag)
	}
	return nil
}
