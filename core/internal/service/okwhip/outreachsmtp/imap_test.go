package outreachsmtp

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

const (
	replyRef      = "ws-0123456789abcdef0123456789abcdef"
	replyID       = "<" + replyRef + "@" + Domain + ">"
	replyFrom     = "From: Buyer <BUYER@kitchen.example>\r\n"
	directReply   = replyFrom + "In-Reply-To: " + replyID + "\r\n\r\n"
	fallbackReply = replyFrom + "References: <prior@kitchen.example>\r\n\t" + replyID + "\r\nAuto-Submitted: no\r\n\r\n"
)

func TestIMAPReplyHeaders(t *testing.T) {
	want := ReplyCandidate{Reference: replyRef, Sender: "buyer@kitchen.example"}
	for _, input := range []string{directReply, fallbackReply, strings.ToLower(directReply),
		replyFrom + "In-Reply-To: " + replyID + "\r\nReferences: <earlier@example.net>\r\n\r\n"} {
		if got, ok := replyHeader([]byte(input)); !ok || got != want {
			t.Errorf("legitimate reply not recognized: %+v", got)
		}
	}
	misleading := strings.Replace(directReply, replyFrom, "From: \"buyer@kitchen.example\" <other@example.org>\r\n", 1)
	if got, ok := replyHeader([]byte(misleading)); !ok || got.Sender != "other@example.org" {
		t.Fatal("display name used as the sender address")
	}
	bad := map[string]string{
		"missing":             "",
		"truncated":           strings.TrimSuffix(directReply, "\r\n"),
		"too-large":           "X-Long: " + strings.Repeat("x", 8192) + "\r\n" + directReply,
		"auto":                "Auto-Submitted: auto-replied\r\n" + directReply,
		"blank-auto":          "Auto-Submitted: \r\n" + directReply,
		"duplicate-auto":      "Auto-Submitted: no\r\n" + fallbackReply,
		"duplicate-from":      replyFrom + directReply,
		"multiple-from":       strings.Replace(directReply, "Buyer <", "other@kitchen.example, Buyer <", 1),
		"forged-display-name": strings.Replace(directReply, replyFrom, "From: \"buyer@kitchen.example\" <invalid>\r\n", 1),
		"missing-from":        strings.TrimPrefix(directReply, replyFrom),
		"missing-id":          replyFrom + "Subject: " + replyID + "\r\n\r\n",
		"duplicate-irt":       "In-Reply-To: " + replyID + "\r\n" + directReply,
		"blank-irt":           "In-Reply-To: \r\n" + fallbackReply,
		"unrelated-parent":    "In-Reply-To: <other@kitchen.example>\r\n" + fallbackReply,
		"duplicate-refs":      "References: " + replyID + "\r\n" + fallbackReply,
		"multiple-ids":        strings.Replace(directReply, replyID, replyID+" "+replyID, 1),
		"not-final-reference": strings.Replace(fallbackReply, replyID, replyID+" <other@kitchen.example>", 1),
		"foreign-domain":      strings.Replace(directReply, "@"+Domain+">", "@"+Domain+".example>", 1),
		"invalid-id":          strings.Replace(directReply, replyRef, "ws-12345", 1),
		"bare-id":             strings.Replace(directReply, replyID, replyRef+"@"+Domain, 1),
	}
	for name, input := range bad {
		if got, ok := replyHeader([]byte(input)); ok || got != (ReplyCandidate{}) {
			t.Errorf("%s wrongly recognized", name)
		}
	}
}

func TestIMAPGatesBeforeDial(t *testing.T) {
	m := sample(t)
	cred, err := SealFor(ProviderAliyun, m.Email, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	never := func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("unexpected IMAP dial")
		return nil, nil
	}
	ctx := context.Background()
	t.Setenv(AliEnabledEnv, "false")
	if _, err := ReadInbox(ctx, never, m.Email, cred, true); err != ErrDisabled {
		t.Fatal(err)
	}
	t.Setenv(AliEnabledEnv, "true")
	if _, err := ReadInbox(ctx, nil, m.Email, cred, true); err != ErrDisabled {
		t.Fatal(err)
	}
	for _, credential := range []string{m.Credential, "", cred + "=", "aliyun." + m.Credential} {
		if _, err := ReadInbox(ctx, never, m.Email, credential, false); err != ErrCredential {
			t.Fatal(err)
		}
	}
	if _, err := ReadInbox(ctx, never, "other@"+Domain, cred, true); err != ErrCredential {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := ReadInbox(canceled, never, m.Email, cred, true); err != ErrTransport {
		t.Fatal(err)
	}
}

// IMAP fixture has no listener or resolver. It checks every client command
// and keeps only verbs, never the authentication payload.
func imapFixture(raw net.Conn, cert tls.Certificate, mode string) (trace string) {
	defer raw.Close()
	_ = raw.SetDeadline(time.Now().Add(4 * time.Second))
	server := tls.Server(raw, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12, MaxVersion: tls.VersionTLS12})
	if server.Handshake() != nil {
		return ""
	}
	if server.ConnectionState().ServerName != "imap.qiye.aliyun.com" {
		return "wrong-sni"
	}
	reader := bufio.NewReader(server)
	send := func(msg string, args ...any) { _, _ = fmt.Fprintf(server, msg+"\r\n", args...) }
	if mode == "preauth" {
		send("* PREAUTH [CAPABILITY IMAP4rev1] not a credential check")
	} else {
		send("* OK [CAPABILITY IMAP4rev1] test service ready")
	}
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return trace
		}
		tag, command, ok := strings.Cut(strings.TrimSuffix(line, "\r\n"), " ")
		if !ok {
			return "bad-tag"
		}
		switch {
		case command == fmt.Sprintf("LOGIN %q %q", testAccount, testPassword):
			trace += "login "
			if mode == "bad-auth" {
				send("%s NO [AUTHENTICATIONFAILED] %s", tag, testPassword)
			} else {
				send("%s OK [CAPABILITY IMAP4rev1] authenticated", tag)
			}
		case command == "EXAMINE INBOX":
			trace += "examine "
			if mode == "no-inbox" {
				send("%s NO folder unavailable", tag)
				continue
			}
			count := 82
			if mode == "empty" {
				count = 0
			}
			if mode == "one" {
				count = 1
			}
			send("* FLAGS (\\Answered \\Seen)")
			send("* %d EXISTS", count)
			send("* 0 RECENT")
			send("* OK [UIDVALIDITY 126] stable")
			if mode == "read-write" {
				send("%s OK [READ-WRITE] refused", tag)
			} else {
				send("%s OK [READ-ONLY] selected", tag)
			}
		case strings.HasPrefix(command, "FETCH "):
			trace += "fetch "
			seq, first, end := "33:82", 33, 82
			if mode == "one" {
				seq, first, end = "1", 1, 1
			}
			if command != "FETCH "+seq+" (BODY.PEEK[HEADER.FIELDS (\"From\" \"In-Reply-To\" \"References\" \"Auto-Submitted\")]<0.8192>)" {
				return "wrong-fetch"
			}
			for n := first; n <= end; n++ {
				content := "Auto-Submitted: auto-generated\r\n" + directReply
				if n == first {
					content = directReply
				}
				if n == first+1 {
					content = fallbackReply
				}
				// Real FETCH responses omit .PEEK, echo the origin only,
				// and may normalize field names and include an extra UID.
				send("* %d FETCH (UID %d BODY[HEADER.FIELDS (FROM IN-REPLY-TO REFERENCES AUTO-SUBMITTED)]<0> {%d}\r\n%s)", n, n+100, len(content), content)
				if mode == "partial-failure" {
					break
				}
			}
			if mode == "partial-failure" {
				send("%s NO backend failure", tag)
			} else {
				send("%s OK completed", tag)
			}
		case command == "LOGOUT":
			send("* BYE closing")
			send("%s OK done", tag)
			return trace + "logout"
		default:
			return "disallowed-command"
		}
	}
}

func TestIMAPTLSAndReadOnlyScan(t *testing.T) {
	const scanTrace = "login examine fetch logout"
	for _, tc := range []struct {
		mode             string
		scan             bool
		want             error
		trace            string
		scanned, matched int
	}{
		{"check", false, nil, "login logout", 0, 0},
		{"empty", true, nil, "login examine logout", 0, 0},
		{"one", true, nil, scanTrace, 1, 1},
		{"last-50", true, nil, scanTrace, 50, 2},
		{"wrong-host", true, ErrTransport, "", 0, 0},
		{"untrusted", false, ErrTransport, "", 0, 0},
		{"preauth", false, ErrTransport, "", 0, 0},
		{"bad-auth", true, ErrAuth, "login ", 0, 0},
		{"no-inbox", true, ErrTransport, "login examine logout", 0, 0},
		{"read-write", true, ErrTransport, "login examine logout", 0, 0},
		{"partial-failure", true, ErrTransport, scanTrace, 0, 0},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			m := sample(t)
			t.Setenv(AliEnabledEnv, "true")
			t.Setenv(EnabledEnv, "false")
			t.Setenv("OKWHIP_AB_TEST_RECIPIENTS", "locked")
			credential, err := SealFor(ProviderAliyun, m.Email, testPassword)
			if err != nil {
				t.Fatal(err)
			}
			name := "imap.qiye.aliyun.com"
			if tc.mode == "wrong-host" {
				name = "smtp.qiye.aliyun.com"
			}
			cert, roots := fixtureCertificate(t, name)
			if tc.mode == "untrusted" {
				roots = x509.NewCertPool()
			}
			result := make(chan string, 1)
			called := false
			dial := func(_ context.Context, network, target string) (net.Conn, error) {
				if called || network != "tcp" || target != "imap.qiye.aliyun.com:993" {
					t.Fatal("unexpected target or retry")
				}
				called = true
				client, server := net.Pipe()
				go func() { result <- imapFixture(server, cert, tc.mode) }()
				return client, nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			inbox, err := readInbox(ctx, dial, m.Email, credential, tc.scan, roots)
			if !called {
				t.Fatal("missing IMAP connection")
			}
			trace := <-result
			if err != tc.want || trace != tc.trace || inbox.Scanned != tc.scanned || len(inbox.Candidates) != tc.matched {
				t.Fatalf("error=%v trace=%q scanned=%d matched=%d", err, trace, inbox.Scanned, len(inbox.Candidates))
			}
			for _, r := range inbox.Candidates {
				if r != (ReplyCandidate{Reference: replyRef, Sender: m.To}) {
					t.Fatal("wrong matched reply")
				}
			}
		})
	}
}
