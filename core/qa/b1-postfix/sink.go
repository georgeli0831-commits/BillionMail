// Synthetic SMTP TLS sink: never accepts MAIL, RCPT or DATA. Keys exist only in memory.
package main

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"flag"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type metrics struct {
	Ready           bool     `json:"ready"`
	Connections     int      `json:"connections"`
	TLS             int      `json:"tls_handshakes"`
	Auth            int      `json:"auth"`
	AuthSucceeded   int      `json:"auth_succeeded"`
	AuthBeforeTLS   int      `json:"auth_before_tls"`
	Mail            int      `json:"mail"`
	MailWithoutAuth int      `json:"mail_without_auth"`
	Rcpt            int      `json:"rcpt"`
	Data            int      `json:"data"`
	SNI             []string `json:"sni"`
	Mechanisms      []string `json:"mechanisms"`
}

type sink struct {
	mu        sync.Mutex
	state     metrics
	dir, mode string
	config    *tls.Config
	implicit  bool
}

func (s *sink) update(fn func(*metrics)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.state)
	data, _ := json.MarshalIndent(s.state, "", "  ")
	path := filepath.Join(s.dir, "sink-state.json")
	if err := os.WriteFile(path+".tmp", data, 0600); err != nil {
		panic("write synthetic metrics")
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		panic("replace synthetic metrics")
	}
}

func certificate(host, mode string) (tls.Certificate, []byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	now := time.Now()
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "B1 synthetic CA"}, NotBefore: now.Add(-72 * time.Hour), NotAfter: now.Add(72 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	dns := host
	if mode == "wrong-hostname" {
		dns = "different.example.invalid"
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), DNSNames: []string{dns}, NotBefore: now.Add(-48 * time.Hour), NotAfter: now.Add(48 * time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
	if mode == "expired" {
		leaf.NotAfter = now.Add(-time.Hour)
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, ca, &leafKey.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, nil, err
	}
	trusted := caDER
	if mode == "unknown-ca" {
		otherKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return tls.Certificate{}, nil, err
		}
		trusted, err = x509.CreateCertificate(rand.Reader, ca, ca, &otherKey.PublicKey, otherKey)
		if err != nil {
			return tls.Certificate{}, nil, err
		}
	}
	return tls.Certificate{Certificate: [][]byte{der, caDER}, PrivateKey: leafKey}, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: trusted}), nil
}

func (s *sink) handle(raw net.Conn) {
	defer raw.Close()
	_ = raw.SetDeadline(time.Now().Add(12 * time.Second))
	s.update(func(m *metrics) { m.Connections++ })
	conn := raw
	secured, authenticated := false, false
	if s.implicit {
		tlsConn := tls.Server(conn, s.config)
		if tlsConn.Handshake() != nil {
			return
		}
		conn = tlsConn
		secured = true
		s.update(func(m *metrics) { m.TLS++ })
	}
	r := bufio.NewReader(conn)
	write := func(value string) { _, _ = fmt.Fprint(conn, value+"\r\n") }
	read := func() string {
		line, err := r.ReadString('\n')
		if err != nil {
			return ""
		}
		return strings.TrimRight(line, "\r\n")
	}
	write("220 b1-sink.example.invalid ESMTP synthetic")
	for {
		line := read()
		if line == "" {
			return
		}
		parts := strings.Fields(line)
		if len(parts) == 0 {
			return
		}
		switch strings.ToUpper(parts[0]) {
		case "EHLO", "HELO":
			write("250-b1-sink.example.invalid")
			if !secured && s.mode != "no-starttls" {
				write("250-STARTTLS")
			}
			if s.mode == "no-auth-advert" {
				write("250 OK")
			} else if s.mode == "unsupported-auth" {
				write("250 AUTH CRAM-MD5")
			} else {
				write("250 AUTH LOGIN PLAIN")
			}
		case "STARTTLS":
			if s.mode == "reject-starttls" {
				write("454 synthetic STARTTLS unavailable")
				continue
			}
			write("220 start TLS")
			c := tls.Server(conn, s.config)
			if c.Handshake() != nil {
				return
			}
			conn = c
			r = bufio.NewReader(conn)
			secured = true
			s.update(func(m *metrics) { m.TLS++ })
		case "AUTH":
			method := ""
			if len(parts) > 1 {
				method = strings.ToUpper(parts[1])
			}
			s.update(func(m *metrics) {
				m.Auth++
				m.Mechanisms = append(m.Mechanisms, method)
				if !secured {
					m.AuthBeforeTLS++
				}
			})
			user, password := "", ""
			switch method {
			case "PLAIN":
				token := ""
				if len(parts) > 2 {
					token = parts[2]
				} else {
					write("334 ")
					token = read()
				}
				raw, _ := base64.StdEncoding.DecodeString(token)
				values := strings.Split(string(raw), "\x00")
				if len(values) >= 3 {
					user, password = values[len(values)-2], values[len(values)-1]
				}
			case "LOGIN":
				token := ""
				if len(parts) > 2 {
					token = parts[2]
				} else {
					write("334 VXNlcm5hbWU6")
					token = read()
				}
				u, _ := base64.StdEncoding.DecodeString(token)
				user = string(u)
				write("334 UGFzc3dvcmQ6")
				p, _ := base64.StdEncoding.DecodeString(read())
				password = string(p)
			default:
				write("504 unsupported mechanism")
				continue
			}
			if secured && s.mode != "wrong-password" && user == "fixture-user" && password == "fixture-password" {
				authenticated = true
				s.update(func(m *metrics) { m.AuthSucceeded++ })
				write("235 authenticated")
			} else {
				write("535 synthetic authentication rejected")
			}
		case "MAIL":
			s.update(func(m *metrics) {
				m.Mail++
				if !authenticated {
					m.MailWithoutAuth++
				}
			})
			write("451 4.3.0 synthetic sink never accepts MAIL")
		case "RCPT":
			s.update(func(m *metrics) { m.Rcpt++ })
			write("550 synthetic sink refuses recipients")
		case "DATA":
			s.update(func(m *metrics) { m.Data++ })
			write("554 synthetic sink never accepts DATA")
			return
		case "QUIT":
			write("221 bye")
			return
		default:
			write("250 OK")
		}
	}
}

func main() {
	host := flag.String("host", "relay.example.invalid", "synthetic DNS peer")
	port := flag.String("port", "587", "local fixture port")
	mode := flag.String("mode", "valid", "synthetic failure mode")
	dir := flag.String("out", "/fixture", "public CA and counters directory")
	implicit := flag.Bool("implicit", false, "implicit TLS")
	flag.Parse()
	if !strings.HasSuffix(*host, ".invalid") {
		panic("only synthetic .invalid names allowed")
	}
	cert, ca, err := certificate(*host, *mode)
	if err != nil {
		panic("synthetic certificate creation failed")
	}
	if err = os.WriteFile(filepath.Join(*dir, "ca.pem"), ca, 0600); err != nil {
		panic("cannot write public fixture CA")
	}
	s := &sink{dir: *dir, mode: *mode, implicit: *implicit, config: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}}
	s.config.GetConfigForClient = func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		s.update(func(m *metrics) { m.SNI = append(m.SNI, hello.ServerName) })
		return nil, nil
	}
	l, err := net.Listen("tcp4", ":"+*port)
	if err != nil {
		panic("cannot listen on synthetic fixture port")
	}
	s.update(func(m *metrics) { m.Ready = true })
	for {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}
