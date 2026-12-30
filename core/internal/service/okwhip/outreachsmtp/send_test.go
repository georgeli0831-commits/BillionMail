package outreachsmtp

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"io"
	"math/big"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

// All traffic stays inside net.Pipe. The test certificate is generated at
// runtime, and the private trust root is inaccessible to production Send.
func fixtureCertificate(t *testing.T, name string) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{name},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, roots
}

type receipt struct {
	secure, auth, mail, rcpt, quit bool
	body                           []byte
}

func runSink(conn net.Conn, cert tls.Certificate, mode string) receipt {
	return runMailSink(conn, cert, mode, false)
}

func runMailSink(conn net.Conn, cert tls.Certificate, mode string, implicitTLS bool) (r receipt) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
	c := textproto.NewConn(conn)
	if implicitTLS {
		config := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
		if mode == "wrong-host" || mode == "untrusted" {
			config.MaxVersion = tls.VersionTLS12
		}
		server := tls.Server(conn, config)
		if server.Handshake() != nil || server.ConnectionState().ServerName != "smtp.qiye.aliyun.com" {
			return
		}
		c = textproto.NewConn(server)
		r.secure = true
	}
	_ = c.PrintfLine("220 test ESMTP")
	for {
		line, err := c.ReadLine()
		if err != nil {
			return
		}
		switch {
		case line == "EHLO "+Domain:
			_ = c.PrintfLine("250-test")
			switch {
			case !r.secure && mode != "no-starttls":
				_ = c.PrintfLine("250-AUTH PLAIN")
				_ = c.PrintfLine("250 STARTTLS")
			case r.secure && mode == "no-auth":
				_ = c.PrintfLine("250 PIPELINING")
			case r.secure && (mode == "no-plain" || mode == "unexpected-prompt"):
				_ = c.PrintfLine("250 AUTH LOGIN")
			default:
				_ = c.PrintfLine("250 AUTH LOGIN PLAIN")
			}
		case line == "STARTTLS":
			if implicitTLS {
				return
			}
			_ = c.PrintfLine("220 Begin TLS")
			config := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
			// An unbuffered pipe cannot exchange a TLS 1.3 client alert
			// simultaneously with the server's final handshake records.
			if mode == "wrong-host" || mode == "untrusted" {
				config.MaxVersion = tls.VersionTLS12
			}
			server := tls.Server(conn, config)
			if server.Handshake() != nil || server.ConnectionState().ServerName != host {
				return
			}
			c = textproto.NewConn(server)
			r.secure = true
		case implicitTLS && line == "AUTH LOGIN":
			if r.auth || (mode != "no-plain" && mode != "unexpected-prompt") {
				return
			}
			r.auth = true
			if mode == "unexpected-prompt" {
				_ = c.PrintfLine("334 %s", base64.StdEncoding.EncodeToString([]byte("Password:")))
				continue
			}
			for _, expected := range []struct{ prompt, response string }{
				{"Username:", testAccount}, {"Password:", testPassword},
			} {
				_ = c.PrintfLine("334 %s", base64.StdEncoding.EncodeToString([]byte(expected.prompt)))
				reply, err := c.ReadLine()
				if err != nil || reply != base64.StdEncoding.EncodeToString([]byte(expected.response)) {
					return
				}
			}
			_ = c.PrintfLine("235 accepted")
		case strings.HasPrefix(line, "AUTH "):
			r.auth = true
			if mode == "ali-auth-limit" {
				_ = c.PrintfLine("454 4.7.1 ESO_FRECTRL: sender limited")
				continue
			}
			expected := base64.StdEncoding.EncodeToString([]byte("\x00" + testAccount + "\x00" + testPassword))
			if !r.secure || mode == "auth-fail" || line != "AUTH PLAIN "+expected {
				_ = c.PrintfLine("535 rejected %s", testPassword)
			} else {
				_ = c.PrintfLine("235 accepted")
			}
		case line == "*":
			_ = c.PrintfLine("501 cancelled")
		case strings.HasPrefix(line, "MAIL FROM:"):
			r.mail = true
			if line != "MAIL FROM:<"+testAccount+">" {
				return
			}
			_ = c.PrintfLine("250 Ok")
		case strings.HasPrefix(line, "RCPT TO:"):
			r.rcpt = true
			if line != "RCPT TO:<buyer@kitchen.example>" {
				return
			}
			switch mode {
			case "rcpt-fail":
				_ = c.PrintfLine("550 unknown test user")
				continue
			case "ali-frequency":
				_ = c.PrintfLine("451 4.7.1 ESO_FRECTRL: %s", testPassword)
				continue
			case "ali-policy-over-address":
				_ = c.PrintfLine("550 5.1.1 ESO_LOCAL_SPAM: %s", testAccount)
				continue
			case "ali-other":
				_ = c.PrintfLine("550 5.7.1 ESO_LOCAL_SPAM_OTHER")
				continue
			case "ali-echo":
				_ = c.PrintfLine("550 5.7.1 <ESO_FRECTRL@example.invalid> mailbox not permitted")
				continue
			case "invalid-address":
				_ = c.PrintfLine("550 5.1.1 unknown test user")
				continue
			case "policy":
				_ = c.PrintfLine("550 5.7.1 policy block")
				continue
			case "temporary":
				_ = c.PrintfLine("451 4.1.1 try later")
				continue
			case "mailbox-full":
				_ = c.PrintfLine("552 5.2.2 mailbox full")
				continue
			}
			_ = c.PrintfLine("250 Ok")
		case line == "DATA":
			_ = c.PrintfLine("354 Continue")
			r.body, err = c.ReadDotBytes()
			if err != nil || mode == "no-receipt" {
				return
			}
			if mode == "data-refused" {
				_ = c.PrintfLine("550 5.1.1 rejected after data")
				continue
			}
			if mode == "ali-after-data" {
				_ = c.PrintfLine("554 ESO_LOCAL_SPAM: %s", testPassword)
				continue
			}
			_ = c.PrintfLine("250 Accepted")
		case line == "QUIT":
			r.quit = true
			_ = c.PrintfLine("221 Bye")
			if implicitTLS {
				// Let smtp.Client.Quit finish the TLS close_notify on net.Pipe.
				_, _ = c.ReadLine()
			}
			return
		default:
			return
		}
	}
}

func TestAuthenticatedDeliveryOnly(t *testing.T) {
	m := sample(t)
	for _, tc := range []struct {
		mode             string
		want             error
		auth, mail, body bool
	}{
		{"no-starttls", ErrTransport, false, false, false},
		{"wrong-host", ErrTransport, false, false, false},
		{"untrusted", ErrTransport, false, false, false},
		{"no-auth", ErrAuth, false, false, false},
		{"no-plain", ErrAuth, false, false, false},
		{"auth-fail", ErrAuth, true, false, false},
		{"rcpt-fail", ErrRejected, true, true, false},
		{"invalid-address", ErrHardBounce, true, true, false},
		{"policy", ErrRejected, true, true, false},
		{"temporary", ErrRejected, true, true, false},
		{"mailbox-full", ErrRejected, true, true, false},
		{"data-refused", ErrRejected, true, true, true},
		{"no-receipt", ErrUnknown, true, true, true},
		{"success", nil, true, true, true},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			name := host
			if tc.mode == "wrong-host" {
				name = "other.example"
			}
			cert, roots := fixtureCertificate(t, name)
			if tc.mode == "untrusted" {
				roots = x509.NewCertPool()
			}
			result := make(chan receipt, 1)
			dials := 0
			dial := func(ctx context.Context, network, target string) (net.Conn, error) {
				dials++
				if network != "tcp" || target != "smtp.gmail.com:587" || dials != 1 {
					t.Fatal("destination changed or retry attempted")
				}
				client, server := net.Pipe()
				go func() { result <- runSink(server, cert, tc.mode) }()
				return client, nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			err := send(ctx, dial, m, roots)
			if err != tc.want || dials != 1 {
				t.Errorf("unexpected redacted status or dial count, dials=%d", dials)
			}
			if dials == 0 {
				return
			}
			r := <-result
			if r.auth != tc.auth || (r.auth && !r.secure) || r.mail != tc.mail || r.rcpt != tc.mail || (len(r.body) > 0) != tc.body {
				t.Fatalf("TLS=%v AUTH=%v MAIL=%v RCPT=%v DATA=%v", r.secure, r.auth, r.mail, r.rcpt, len(r.body) > 0)
			}
			if tc.mode == "success" {
				checkWire(t, m, r.body)
			}
		})
	}
}

func checkWire(t *testing.T, m Message, wire []byte) {
	t.Helper()
	if bytes.Contains(wire, []byte(testPassword)) || bytes.Contains(wire, []byte(m.Credential)) {
		t.Fatal("secret in email")
	}
	message, err := mail.ReadMessage(bytes.NewReader(wire))
	if err != nil {
		t.Fatal("unreadable message")
	}
	for _, k := range []string{"From", "Reply-To"} {
		addr, err := mail.ParseAddress(message.Header.Get(k))
		if err != nil || addr.Address != m.Email || addr.Name != m.Name {
			t.Fatal("identity mismatch")
		}
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(message.Header.Get("Subject"))
	if err != nil || subject != m.Subject || message.Header.Get("To") != m.To ||
		message.Header.Get("List-Unsubscribe") != "<"+m.UnsubscribeURL+">" ||
		message.Header.Get("List-Unsubscribe-Post") != "List-Unsubscribe=One-Click" {
		t.Fatal("missing or altered headers")
	}
	body, err := io.ReadAll(quotedprintable.NewReader(message.Body))
	if err != nil {
		t.Fatal("invalid body")
	}
	value := strings.ReplaceAll(string(body), "\r\n", "\n")
	for _, part := range []string{strings.ReplaceAll(m.Body, "\r\n", "\n"), m.Company, m.PostalAddress, `reply "unsubscribe"`, m.UnsubscribeURL} {
		if !strings.Contains(value, part) {
			t.Fatal("missing body or required footer")
		}
	}
}

func TestDisabledBeforeDial(t *testing.T) {
	m := sample(t)
	dial := func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("closed gate attempted a connection")
		return nil, nil
	}
	for _, variable := range []string{EnabledEnv, "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_U2_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED", "BILLIONMAIL_OKWHIP_U2_PUBLIC_ORIGIN", "OKWHIP_AB_TEST_RECIPIENTS"} {
		t.Run(variable, func(t *testing.T) {
			t.Setenv(variable, "invalid")
			if Send(context.Background(), dial, m) != ErrDisabled {
				t.Fatal("disabled guard ignored")
			}
		})
	}
	if Send(context.Background(), nil, m) != ErrDisabled {
		t.Fatal("missing broker")
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if Send(canceled, dial, m) != ErrTransport {
		t.Fatal("canceled context not respected")
	}
	m.Credential = "invalid"
	if Send(context.Background(), dial, m) != ErrCredential {
		t.Fatal("invalid credential")
	}
}

func TestDiagnosticsDoNotExposeEnvelope(t *testing.T) {
	m := sample(t)
	diagnostic := fmt.Sprintf("%v %+v %#v", m, m, m)
	for _, field := range []string{m.Email, m.To, m.Credential, m.UnsubscribeURL, m.Body} {
		if strings.Contains(diagnostic, field) {
			t.Fatal("diagnostic contains private message fields")
		}
	}
}
