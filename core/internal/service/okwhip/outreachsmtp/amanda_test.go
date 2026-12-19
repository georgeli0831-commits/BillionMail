package outreachsmtp

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"io"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

func amandaFixture(t *testing.T) Message {
	t.Helper()
	m := sample(t)
	t.Setenv(EnabledEnv, "false")
	t.Setenv(AliEnabledEnv, "true")
	t.Setenv(AmandaEnabledEnv, "true")
	m.Email, m.Name = "amanda@okwhiptrade.com", "Amanda"
	m.Reference = "ws-" + strings.Repeat("a", 32)
	m.Company = "Fangchenggang Huaou Gas Co.,Ltd"
	m.PostalAddress = "No. 251 Xiaolongmen Street, Gongche Town, Gangkou District, Fangchenggang, Guangxi, 538004, China"
	m.Subject = "Requested culinary product sheet"
	m.Body = "Thank you for requesting the product sheet for your kitchen."
	var err error
	m.Credential, err = SealFor(ProviderAliyun, m.Email, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestAmandaIdentityAndGates(t *testing.T) {
	m := amandaFixture(t)
	never := func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("blocked message reached the broker")
		return nil, nil
	}
	ctx := context.Background()
	if !AmandaEnabled() || SendAmanda(ctx, nil, m) != ErrDisabled || Send(ctx, never, m) != ErrDisabled {
		t.Fatal("Amanda requires its own submission route")
	}
	for _, gate := range []struct{ key, value string }{
		{AmandaEnabledEnv, ""}, {AliEnabledEnv, "false"}, {EnabledEnv, "true"},
		{"BILLIONMAIL_OKWHIP_U1_ENABLED", "false"}, {"BILLIONMAIL_OKWHIP_U2_ENABLED", "false"},
		{"BILLIONMAIL_OKWHIP_BM4_ENABLED", "false"}, {"BILLIONMAIL_OKWHIP_U2_PUBLIC_ORIGIN", "https://other.invalid"},
		{"OKWHIP_AB_TEST_RECIPIENTS", "locked"},
	} {
		t.Run(gate.key, func(t *testing.T) {
			t.Setenv(gate.key, gate.value)
			if AmandaEnabled() || SendAmanda(ctx, never, m) != ErrDisabled {
				t.Fatal("closed submission gate ignored")
			}
			if gate.key == EnabledEnv && Send(ctx, never, m) != ErrDisabled {
				t.Fatal("conflicting flags opened general SMTP")
			}
		})
	}
	other, err := SealFor(ProviderAliyun, testAccount, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	gmail, err := Seal(AmandaEmail, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		label string
		edit  func(*Message)
	}{
		{"different mailbox", func(v *Message) { v.Email, v.Credential = testAccount, other }},
		{"wrong account secret", func(v *Message) { v.Credential = other }},
		{"wrong provider", func(v *Message) { v.Credential = gmail }},
		{"different name", func(v *Message) { v.Name = "Alex" }},
		{"different company", func(v *Message) { v.Company = "Another company" }},
		{"different postal address", func(v *Message) { v.PostalAddress = "Another postal address" }},
		{"missing reply reference", func(v *Message) { v.Reference = "" }},
		{"missing one-click link", func(v *Message) { v.UnsubscribeURL = "" }},
		{"self", func(v *Message) { v.To = strings.ToUpper(v.Email) }},
		{"two recipients", func(v *Message) { v.To += ",other@kitchen.example" }},
		{"header injection", func(v *Message) { v.Subject += "\r\nBcc: other@kitchen.example" }},
	} {
		altered := m
		tc.edit(&altered)
		if err := SendAmanda(ctx, never, altered); err == nil {
			t.Fatalf("%s accepted", tc.label)
		}
	}
}

// A scripted, single-recipient SMTP exchange. All traffic stays in net.Pipe.
// Require implicit TLS and authenticate Amanda herself before accepting DATA.
func amandaTLSSink(conn net.Conn, cert tls.Certificate, dropReceipt bool) []byte {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
	server := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
	if server.Handshake() != nil || server.ConnectionState().ServerName != "smtp.qiye.aliyun.com" {
		return nil
	}
	c := textproto.NewConn(server)
	auth := base64.StdEncoding.EncodeToString([]byte("\x00" + AmandaEmail + "\x00" + testPassword))
	if c.PrintfLine("220 synthetic ESMTP") != nil {
		return nil
	}
	for _, step := range []struct{ command, response string }{
		{"EHLO " + Domain, "250-test\r\n250 AUTH PLAIN"},
		{"AUTH PLAIN " + auth, "235 Accepted"},
		{"MAIL FROM:<" + AmandaEmail + ">", "250 Ok"},
		{"RCPT TO:<buyer@kitchen.example>", "250 Ok"},
		{"DATA", "354 Continue"},
	} {
		line, err := c.ReadLine()
		if err != nil || line != step.command || c.PrintfLine("%s", step.response) != nil {
			return nil
		}
	}
	wire, err := c.ReadDotBytes()
	if err != nil {
		return nil
	}
	if dropReceipt {
		return wire
	}
	if c.PrintfLine("250 Accepted") != nil {
		return nil
	}
	if line, err := c.ReadLine(); err != nil || line != "QUIT" || c.PrintfLine("221 Bye") != nil {
		return nil
	}
	_, _ = c.ReadLine() // consume TLS close_notify
	return wire
}

func TestAmandaImplicitTLS(t *testing.T) {
	m := amandaFixture(t)
	cert, roots := fixtureCertificate(t, "smtp.qiye.aliyun.com")
	for _, tc := range []struct {
		mode string
		want error
	}{{"accepted", nil}, {"lost receipt", ErrUnknown}} {
		t.Run(tc.mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			captured := make(chan []byte, 1)
			called := false
			dial := func(_ context.Context, network, target string) (net.Conn, error) {
				if called || network != "tcp" || target != "smtp.qiye.aliyun.com:465" {
					t.Fatal("wrong route or retry")
				}
				called = true
				client, server := net.Pipe()
				go func() { captured <- amandaTLSSink(server, cert, tc.want == ErrUnknown) }()
				return client, nil
			}
			if err := sendAmanda(ctx, dial, m, roots); err != tc.want || !called {
				t.Fatalf("unexpected SMTP result: %v", err)
			}
			wire := <-captured
			expected := m
			expected.Name = "Amanda | OK Whip"
			checkWire(t, expected, wire)
			message, err := mail.ReadMessage(bytes.NewReader(wire))
			if err != nil || message.Header.Get("Message-ID") != "<"+m.Reference+"@"+Domain+">" ||
				message.Header.Get("Cc") != "" || message.Header.Get("Bcc") != "" {
				t.Fatal("wrong reply identifier or extra recipients")
			}
			decoded, err := io.ReadAll(quotedprintable.NewReader(message.Body))
			body := strings.ReplaceAll(string(decoded), "\r\n", "\n")
			if err != nil || body != m.Body+"\n\n"+AmandaFooter(m.UnsubscribeURL)+"\n" ||
				!strings.Contains(body, "For culinary use only · 21+\nDo not inhale.") {
				t.Fatal("message and footer differ from the reviewed text")
			}
		})
	}
}
