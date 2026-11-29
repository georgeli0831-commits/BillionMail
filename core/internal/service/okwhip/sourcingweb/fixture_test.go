package sourcingweb

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

type webFixture struct {
	fetcher *Fetcher
	server  *httptest.Server
	mu      sync.Mutex
	dials   []string
}

func newWebFixture(t *testing.T, handler http.HandlerFunc, resolver ipResolver) *webFixture {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Synthetic source fixture"}, DNSNames: []string{"example.com", "target.example.org", "target.example.com"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true, IsCA: true}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(certificate)
	fixture := &webFixture{}
	fixture.server = httptest.NewUnstartedServer(handler)
	fixture.server.Config.ErrorLog = log.New(io.Discard, "", 0)
	fixture.server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	fixture.server.StartTLS()
	t.Cleanup(fixture.server.Close)
	if resolver == nil {
		resolver = publicResolver()
	}
	o, _ := defaults(Options{})
	o.MinInterval = time.Millisecond
	fixture.fetcher = newFetcher(o, resolver, func(ctx context.Context, network, address string) (net.Conn, error) {
		fixture.mu.Lock()
		fixture.dials = append(fixture.dials, address)
		fixture.mu.Unlock()
		if address != "8.8.8.8:443" {
			t.Errorf("dial did not pin checked literal: %s", address)
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", fixture.server.Listener.Addr().String())
	}, roots)
	return fixture
}

func serveRobots(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, body)
}
func servePage(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, body)
}
