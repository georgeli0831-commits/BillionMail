package webhook

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func transportFixture(t *testing.T, handler http.HandlerFunc) (*httptest.Server, *http.Client, *atomic.Int64, *atomic.Int64) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "BM2 synthetic TLS"}, DNSNames: []string{"callback.example.invalid"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(handler)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12}
	server.EnableHTTP2 = true
	connections := new(atomic.Int64)
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	server.StartTLS()
	t.Cleanup(server.Close)
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	endpoint, _ := url.Parse("https://callback.example.invalid:" + port)
	lookups := new(atomic.Int64)
	resolver := resolverFunc(func(context.Context, string, string) ([]netip.Addr, error) {
		lookups.Add(1)
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	})
	client := guardedClient(endpoint, resolver, func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != net.JoinHostPort("8.8.8.8", port) {
			t.Errorf("not literal verified IP: %s", address)
		}
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	})
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(parsed)
	client.Transport.(*http.Transport).TLSClientConfig.RootCAs = roots
	return server, client, connections, lookups
}

func TestBM2TransportActualTLSHTTP1FreshConnectionsAndNoProxy(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("ALL_PROXY", "http://127.0.0.1:1")
	requests := new(atomic.Int64)
	server, client, connections, lookups := transportFixture(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.TLS.ServerName != "callback.example.invalid" || r.ProtoMajor != 1 || !strings.HasPrefix(r.Host, "callback.example.invalid:") {
			t.Errorf("host/TLS/HTTP mismatch: %s %s %d", r.Host, r.TLS.ServerName, r.ProtoMajor)
		}
		if r.Header.Get("Accept-Encoding") != "" {
			t.Error("compression enabled")
		}
		w.WriteHeader(204)
	})
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	for i := 0; i < 2; i++ {
		response, err := client.Post("https://callback.example.invalid:"+port, "application/json", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
	}
	if requests.Load() != 2 || connections.Load() != 2 || lookups.Load() != 2 {
		t.Fatalf("requests=%d connections=%d DNS=%d", requests.Load(), connections.Load(), lookups.Load())
	}
	transport := client.Transport.(*http.Transport)
	if transport.Proxy != nil || transport.DialTLS != nil || transport.DialTLSContext != nil || transport.TLSClientConfig.InsecureSkipVerify || !transport.DisableKeepAlives || transport.ForceAttemptHTTP2 || transport.TLSNextProto == nil {
		t.Fatal("guard relaxed")
	}
}

func TestBM2TransportRedirectAndLargeAcknowledgment(t *testing.T) {
	requests := new(atomic.Int64)
	server, client, _, _ := transportFixture(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch r.URL.Path {
		case "/redirect":
			w.Header().Set("Location", "https://127.0.0.1/private")
			w.WriteHeader(307)
		case "/large":
			w.Header().Set("Content-Length", "1000000000")
			w.WriteHeader(202)
			w.(http.Flusher).Flush()
			for i := 0; i < 256; i++ {
				if _, err := io.WriteString(w, strings.Repeat("x", 64<<10)); err != nil {
					return
				}
			}
		case "/headers":
			w.Header().Set("X-Large", strings.Repeat("x", 64<<10))
			w.WriteHeader(200)
		}
	})
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	base := "https://callback.example.invalid:" + port
	response, err := client.Post(base+"/redirect", "application/json", strings.NewReader("{}"))
	if err != nil || response.StatusCode != 307 {
		t.Fatalf("redirect: %v", err)
	}
	response.Body.Close()
	if requests.Load() != 1 {
		t.Fatal("followed redirect")
	}
	started := time.Now()
	response, err = client.Post(base+"/large", "application/json", strings.NewReader("{}"))
	if err != nil || response.StatusCode != 202 {
		t.Fatalf("headers: %v", err)
	}
	response.Body.Close()
	if time.Since(started) > time.Second {
		t.Fatal("response body drained")
	}
	response, err = client.Post(base+"/headers", "application/json", strings.NewReader("{}"))
	if response != nil {
		response.Body.Close()
	}
	if err == nil {
		t.Fatal("oversized headers accepted")
	}
}

func TestBM2TransportRevalidatesDNSAndPreservesCertificateChecks(t *testing.T) {
	values := testEnvironment()
	calls, dials := 0, 0
	resolver := resolverFunc(func(context.Context, string, string) ([]netip.Addr, error) {
		calls++
		if calls == 1 {
			return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
		}
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	})
	cfg, err := loadConfig(context.Background(), mapLookup(values), resolver)
	if err != nil {
		t.Fatal(err)
	}
	client := guardedClient(cfg.endpoint, resolver, func(context.Context, string, string) (net.Conn, error) { dials++; return nil, io.EOF })
	response, err := client.Post(cfg.endpoint.String(), "application/json", strings.NewReader("{}"))
	if response != nil {
		response.Body.Close()
	}
	if err == nil || dials != 0 || calls != 2 {
		t.Fatalf("rebind: err=%v dials=%d lookups=%d", err, dials, calls)
	}
	if _, err = client.Transport.(*http.Transport).DialContext(context.Background(), "tcp", "elsewhere.invalid:443"); err == nil {
		t.Fatal("foreign destination accepted")
	}
	server, client, _, _ := transportFixture(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	client.Transport.(*http.Transport).TLSClientConfig.ServerName = "wrong.example.invalid"
	response, err = client.Post("https://callback.example.invalid:"+port, "application/json", strings.NewReader("{}"))
	if response != nil {
		response.Body.Close()
	}
	if err == nil {
		t.Fatal("wrong certificate name accepted")
	}
}
