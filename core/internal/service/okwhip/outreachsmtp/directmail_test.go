package outreachsmtp

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"net"
	"net/mail"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const dmTestPassword = "isolated-fixture-secret"

func directMailFixture(t *testing.T) Message {
	t.Helper()
	m := amandaFixture(t)
	m.Credential = ""
	path := filepath.Join(t.TempDir(), "directmail-smtp-password")
	if err := os.WriteFile(path, []byte(dmTestPassword+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{
		DirectMailPasswordFileEnv: path, DirectMailEnabledEnv: "true",
		"BILLIONMAIL_OKWHIP_DEPLOY_PROFILE":          "production-v1",
		"BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED":       "true",
		"BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED": "true",
		"BILLIONMAIL_OKWHIP_AMANDA_TEST_SCOPE":       "",
		"BILLIONMAIL_OKWHIP_DIRECTMAIL_PASSWORD":     "",
	} {
		t.Setenv(key, value)
	}
	return m
}

func TestDirectMailIsolation(t *testing.T) {
	m := directMailFixture(t)
	ctx := context.Background()
	if !DirectMailEnabled() {
		t.Fatal("complete isolated profile rejected")
	}
	never := func(context.Context, string, string) (net.Conn, error) { t.Fatal("unapproved dial"); return nil, nil }
	for key, value := range map[string]string{
		DirectMailEnabledEnv: "", AliEnabledEnv: "false", AmandaEnabledEnv: "false", EnabledEnv: "true",
		"BILLIONMAIL_OKWHIP_DEPLOY_PROFILE": "local", "BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED": "false",
		"BILLIONMAIL_OKWHIP_OUTREACH_BROKER_ENABLED": "false", "BILLIONMAIL_OKWHIP_U2_ENABLED": "false",
		"BILLIONMAIL_OKWHIP_AMANDA_TEST_SCOPE": "private", "BILLIONMAIL_OKWHIP_DIRECTMAIL_PASSWORD": "plaintext",
		DirectMailPasswordFileEnv: "relative", "OKWHIP_AB_TEST_RECIPIENTS": "private",
	} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, value)
			if DirectMailEnabled() || SendDirectMail(ctx, never, m) == nil {
				t.Fatal("accepted closed gate")
			}
		})
	}
	amanda := amandaFixture(t)
	if SendDirectMail(ctx, never, amanda) != ErrIdentity || SendAmanda(ctx, never, m) == nil {
		t.Fatal("cross-channel credential accepted")
	}
	for _, edit := range []func(*Message){
		func(msg *Message) { msg.Email = DirectMailFrom }, func(msg *Message) { msg.Company = "Other" },
		func(msg *Message) { msg.To = DirectMailFrom }, func(msg *Message) { msg.InReplyTo = "<test@example.org>" },
		func(msg *Message) { msg.AutoReply = true }, func(msg *Message) { msg.UnsubscribeURL = "" },
		func(msg *Message) { msg.To += ",second@example.org" }, func(msg *Message) { msg.Subject += "\r\nX-AliDM-Trace: enabled" },
	} {
		modified := m
		edit(&modified)
		if SendDirectMail(ctx, never, modified) == nil {
			t.Fatal("accepted invalid message")
		}
	}
	path := os.Getenv(DirectMailPasswordFileEnv)
	if err := os.Symlink(path, path+"-link"); err != nil {
		t.Fatal(err)
	}
	t.Setenv(DirectMailPasswordFileEnv, path+"-link")
	if DirectMailEnabled() {
		t.Fatal("accepted symlink")
	}
	t.Setenv(DirectMailPasswordFileEnv, path)
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if DirectMailEnabled() {
		t.Fatal("accepted readable secret")
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "short", dmTestPassword + "\r\n", dmTestPassword + "\nextra", strings.Repeat("a", 65)} {
		if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if DirectMailEnabled() || SendDirectMail(ctx, never, m) != ErrCredential {
			t.Fatal("invalid secret")
		}
	}
}

// Full implicit TLS and SMTP exchange over net.Pipe. No sockets or DNS.
func directMailSink(conn net.Conn, cert tls.Certificate, mode string) []byte {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
	server := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12, MaxVersion: tls.VersionTLS12})
	if server.Handshake() != nil || server.ConnectionState().ServerName != "smtpdm.aliyun.com" {
		return nil
	}
	c := textproto.NewConn(server)
	expect := func(command, reply string) bool {
		got, err := c.ReadLine()
		return err == nil && got == command && c.PrintfLine("%s", reply) == nil
	}
	encode := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	if c.PrintfLine("220 synthetic ESMTP") != nil {
		return nil
	}
	if mode == "login" {
		if !expect("EHLO "+Domain, "250-test\r\n250 AUTH LOGIN") ||
			!expect("AUTH LOGIN", "334 "+encode("Username:")) ||
			!expect(encode(DirectMailFrom), "334 "+encode("Password:")) ||
			!expect(encode(dmTestPassword), "235 Accepted") {
			return nil
		}
	} else {
		authReply := "235 Accepted"
		if mode == "auth-error" {
			authReply = "535 " + dmTestPassword
		}
		if !expect("EHLO "+Domain, "250-test\r\n250 AUTH PLAIN LOGIN") ||
			!expect("AUTH PLAIN "+encode("\x00"+DirectMailFrom+"\x00"+dmTestPassword), authReply) {
			return nil
		}
		if mode == "auth-error" {
			expect("QUIT", "221 Bye")
			return nil
		}
	}
	if !expect("MAIL FROM:<"+DirectMailFrom+">", "250 Ok") || !expect("RCPT TO:<buyer@kitchen.example>", "250 Ok") || !expect("DATA", "354 Continue") {
		return nil
	}
	wire, err := c.ReadDotBytes()
	if err != nil {
		return nil
	}
	if mode == "lost" {
		return wire
	}
	if c.PrintfLine("250 Accepted") != nil || !expect("QUIT", "221 Bye") {
		return nil
	}
	_, _ = c.ReadLine()
	return wire
}

func TestDirectMailSubmission(t *testing.T) {
	m := directMailFixture(t)
	m.Design = imageLetter(DesignBlock{Kind: "whatsapp", Text: "Ask us", Href: contactLink})
	m.Tracking = &AmandaTracking{Open: strings.Repeat("A", 43), Clicks: map[int]string{1: strings.Repeat("B", 42) + "A"}}
	for _, tc := range []struct {
		mode string
		want error
	}{{"plain", nil}, {"login", nil}, {"lost", ErrUnknown}, {"auth-error", ErrAuth}, {"wrong-host", ErrTransport}, {"untrusted", ErrTransport}} {
		t.Run(tc.mode, func(t *testing.T) {
			host := "smtpdm.aliyun.com"
			if tc.mode == "wrong-host" {
				host = aliSMTPHost
			}
			cert, roots := fixtureCertificate(t, host)
			if tc.mode == "untrusted" {
				roots = x509.NewCertPool()
			}
			wire := make(chan []byte, 1)
			called := false
			dial := func(_ context.Context, network, addr string) (net.Conn, error) {
				if called || network != "tcp" || addr != "smtpdm.aliyun.com:465" {
					t.Fatal("wrong route or retry")
				}
				called = true
				a, b := net.Pipe()
				go func() { wire <- directMailSink(b, cert, tc.mode) }()
				return a, nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := sendDirectMail(ctx, dial, m, roots); err != tc.want || !called {
				t.Fatalf("unexpected result %v", err)
			}
			raw := <-wire
			if tc.want != nil && tc.want != ErrUnknown {
				if len(raw) > 0 {
					t.Fatal("DATA received after failure")
				}
				return
			}
			msg, err := mail.ReadMessage(bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			for header, addr := range map[string]string{"From": "amanda@dm.okwhiptrade.com", "Reply-To": "amanda@okwhiptrade.com"} {
				a, e := mail.ParseAddress(msg.Header.Get(header))
				if e != nil || a.Address != addr || a.Name != AmandaDisplayName {
					t.Fatal("wrong sender identity")
				}
			}
			if msg.Header.Get("Message-ID") != "<"+m.Reference+"@"+Domain+">" || msg.Header.Get("List-Unsubscribe") != "<"+m.UnsubscribeURL+">" ||
				msg.Header.Get("List-Unsubscribe-Post") != "List-Unsubscribe=One-Click" || msg.Header.Get("X-AliDM-Trace") != "" ||
				bytes.Contains(raw, []byte(dmTestPassword)) {
				t.Fatal("headers altered or leaked credential")
			}
			alt := partReader(t, msg.Header.Get("Content-Type"), "multipart/alternative", msg.Body)
			plain, _ := readDesignPart(t, alt, "text/plain; charset=utf-8")
			rich, _ := readDesignPart(t, alt, "text/html; charset=utf-8")
			if !strings.Contains(plain, contactLink) || strings.Contains(plain, trackingPrefix) ||
				strings.Count(rich, trackingPrefix) != 2 || !strings.Contains(rich, trackingPrefix+m.Tracking.Open) ||
				!strings.Contains(rich, trackingPrefix+m.Tracking.Clicks[1]) || !strings.Contains(rich, m.UnsubscribeURL) {
				t.Fatal("tracking or opt-out link changed")
			}
		})
	}
}
