package mail_service

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type smtpTLSFixture struct {
	listener                                    net.Listener
	config                                      *tls.Config
	implicit, advertiseTLS, rejectTLS, failAuth bool
	authMethods                                 string
	auth, unsafeAuth, mail                      atomic.Int64
	mu                                          sync.Mutex
	helos, methods                              []string
}

func fixtureCertificate(t *testing.T, dns string, expired bool) (tls.Certificate, []byte) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "synthetic fixture CA"}, NotBefore: now.Add(-48 * time.Hour), NotAfter: now.Add(48 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(2), DNSNames: []string{dns}, NotBefore: now.Add(-24 * time.Hour), NotAfter: now.Add(24 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	if expired {
		cert.NotAfter = now.Add(-time.Hour)
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der, caDER}, PrivateKey: key}, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
}

func trustFixtureCA(t *testing.T, ca []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(path, ca, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(SMTPCAFileEnv, path)
}

func newTLSFixture(t *testing.T, cert tls.Certificate, implicit bool, configure ...func(*smtpTLSFixture)) *smtpTLSFixture {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &smtpTLSFixture{listener: listener, config: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}, implicit: implicit, advertiseTLS: true, authMethods: "LOGIN PLAIN CRAM-MD5"}
	for _, apply := range configure {
		apply(f)
	}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go f.serve(conn)
		}
	}()
	t.Cleanup(func() { _ = listener.Close() })
	return f
}

func (f *smtpTLSFixture) sender(t *testing.T, method string) *EmailSender {
	t.Helper()
	_, port, _ := net.SplitHostPort(f.listener.Addr().String())
	sender := &EmailSender{Host: "localhost", Port: port, UserName: "fixture-user", Password: "fixture-password", AuthMethod: method, HeloName: "sender.example.invalid", RequireTLS: true}
	t.Cleanup(func() {
		if sender.client != nil {
			_ = sender.client.Close()
		}
	})
	return sender
}

func (f *smtpTLSFixture) serve(raw net.Conn) {
	defer raw.Close()
	_ = raw.SetDeadline(time.Now().Add(5 * time.Second))
	conn := raw
	secured := false
	if f.implicit {
		c := tls.Server(conn, f.config)
		if c.Handshake() != nil {
			return
		}
		conn = c
		secured = true
	}
	reader := bufio.NewReader(conn)
	write := func(value string) { _, _ = fmt.Fprint(conn, value+"\r\n") }
	write("220 synthetic.invalid ESMTP")
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "EHLO ") || strings.HasPrefix(line, "HELO "):
			f.mu.Lock()
			f.helos = append(f.helos, strings.Fields(line)[1])
			f.mu.Unlock()
			write("250-synthetic.invalid")
			if !secured && f.advertiseTLS {
				write("250-STARTTLS")
			}
			write("250 AUTH " + f.authMethods)
		case line == "STARTTLS":
			if f.rejectTLS {
				write("454 AUTH not enabled: synthetic STARTTLS rejected")
				continue
			}
			write("220 ready for TLS")
			c := tls.Server(conn, f.config)
			if c.Handshake() != nil {
				return
			}
			conn = c
			reader = bufio.NewReader(conn)
			secured = true
		case strings.HasPrefix(line, "AUTH "):
			f.auth.Add(1)
			if !secured {
				f.unsafeAuth.Add(1)
			}
			method := strings.Fields(line)[1]
			f.mu.Lock()
			f.methods = append(f.methods, method)
			f.mu.Unlock()
			switch method {
			case "LOGIN":
				write("334 " + base64.StdEncoding.EncodeToString([]byte("Username:")))
				if _, err = reader.ReadString('\n'); err != nil {
					return
				}
				write("334 " + base64.StdEncoding.EncodeToString([]byte("Password:")))
				if _, err = reader.ReadString('\n'); err != nil {
					return
				}
			case "CRAM-MD5":
				write("334 " + base64.StdEncoding.EncodeToString([]byte("synthetic-challenge")))
				if _, err = reader.ReadString('\n'); err != nil {
					return
				}
			}
			if f.failAuth {
				write("535 authentication failed")
			} else {
				write("235 authenticated")
			}
		case line == "QUIT":
			write("221 bye")
			return
		case strings.HasPrefix(line, "MAIL ") || strings.HasPrefix(line, "RCPT ") || line == "DATA":
			f.mail.Add(1)
			write("550 fixture never accepts mail")
		default:
			write("250 OK")
		}
	}
}
