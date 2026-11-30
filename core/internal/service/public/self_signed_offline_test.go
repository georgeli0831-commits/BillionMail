package public

import (
	"billionmail-core/internal/service/outboundpolicy"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type offlineCertHTTPTrap func(*http.Request) (*http.Response, error)

func (fn offlineCertHTTPTrap) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func trapOfflineCertHTTP(t *testing.T) *int {
	t.Helper()
	calls := new(int)
	original := http.DefaultClient
	http.DefaultClient = &http.Client{Transport: offlineCertHTTPTrap(func(*http.Request) (*http.Response, error) {
		*calls++
		return nil, errors.New("synthetic external access denied")
	})}
	t.Cleanup(func() { http.DefaultClient = original })
	return calls
}

func TestConsoleSelfSignedFreshVolumeOffline(t *testing.T) {
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	t.Setenv("BILLIONMAIL_HOSTNAME", "Console.Example.Invalid")
	calls := trapOfflineCertHTTP(t)
	directory := t.TempDir()
	sp := &selfSignedCertProvider{certFile: filepath.Join(directory, "ssl", "cert.pem"), privateKeyFile: filepath.Join(directory, "ssl", "key.pem")}
	sp.Generate()
	certPEM, err := os.ReadFile(sp.certFile)
	if err != nil {
		t.Fatal("fresh console certificate was not created:", err)
	}
	keyPEM, err := os.ReadFile(sp.privateKeyFile)
	if err != nil {
		t.Fatal("fresh console key was not created:", err)
	}
	if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
		t.Fatal("generated TLS pair is invalid:", err)
	}
	block, _ := pem.Decode(certPEM)
	if block == nil {
		t.Fatal("missing certificate PEM")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"console.example.invalid", "localhost", "127.0.0.1", "::1"} {
		if err := cert.VerifyHostname(host); err != nil {
			t.Errorf("missing local/configured certificate identity %s", host)
		}
	}
	if key, ok := cert.PublicKey.(*rsa.PublicKey); !ok || key.N.BitLen() < 2048 {
		t.Error("leaf RSA key must be at least 2048 bits")
	}
	info, err := os.Stat(sp.privateKeyFile)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Error("generated private key must have mode 0600")
	}
	if _, _, err := sp.loadRootCertificate(certPEM, nil); err == nil {
		t.Error("missing root key PEM must return an error")
	}
	if err := os.Chmod(sp.privateKeyFile, 0640); err != nil {
		t.Fatal(err)
	}
	sp.Generate()
	again, _ := os.ReadFile(sp.certFile)
	keyAgain, _ := os.ReadFile(sp.privateKeyFile)
	info, _ = os.Stat(sp.privateKeyFile)
	if !reflect.DeepEqual(certPEM, again) || !reflect.DeepEqual(keyPEM, keyAgain) || info.Mode().Perm() != 0640 || *calls != 0 {
		t.Error("existing certificate changed or external HTTP was attempted")
	}
}

func TestConsoleSelfSignedIdentityBoundaries(t *testing.T) {
	external := func() (string, string, error) { panic("console attempted external identity lookup") }
	addresses := func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("192.0.2.15")}, &net.IPAddr{IP: net.ParseIP("192.0.2.15")}, &net.IPAddr{IP: net.IPv4zero}}, nil
	}
	name, dns, ips, err := selfSignedIdentity(false, "console.example.invalid.", addresses, external)
	if err != nil || name != "console.example.invalid" || len(dns) != 2 || len(ips) != 3 {
		t.Fatal("configured/local/loopback identities were not normalized and deduplicated")
	}
	for _, host := range []string{".", "https://bad.invalid", "bad.invalid:443", "bad\n.invalid", "*.example.invalid", "0.0.0.0", "224.0.0.1"} {
		if _, _, _, err := selfSignedIdentity(false, host, addresses, external); err == nil {
			t.Errorf("invalid certificate identity accepted: %q", host)
		}
	}
	unavailable := func() ([]net.Addr, error) { return nil, errors.New("synthetic interfaces denied") }
	name, _, ips, err = selfSignedIdentity(false, "", unavailable, external)
	if err != nil || name != "localhost" || len(ips) != 2 {
		t.Error("loopback fallback must work without interface access")
	}
	_, _, ips, err = selfSignedIdentity(false, "192.0.2.8", unavailable, external)
	if err != nil || len(ips) != 3 {
		t.Error("explicit IP identity must be an IP SAN")
	}
	failure := errors.New("synthetic discovery failure")
	_, _, _, err = selfSignedIdentity(true, "", nil, func() (string, string, error) { return "", "", failure })
	if !errors.Is(err, failure) {
		t.Error("mail-enabled discovery error must propagate")
	}
	_, _, ips, err = selfSignedIdentity(true, "", nil, func() (string, string, error) { return "203.0.113.1", "192.0.2.1", nil })
	if err != nil || len(ips) != 2 {
		t.Error("mail-enabled discovered IP behavior must remain available")
	}
}

func TestConsoleSelfSignedMalformedInputsReturnErrors(t *testing.T) {
	sp := &selfSignedCertProvider{}
	if _, _, err := sp.generateCACert(nil); err == nil {
		t.Error("nil CA template must return error")
	}
	if _, _, err := sp.generateCert(nil, nil, nil); err == nil {
		t.Error("nil signing inputs must return error")
	}
	for _, input := range [][2][]byte{{nil, nil}, {[]byte("not PEM"), []byte("not PEM")}, {pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("invalid DER")}), nil}} {
		if _, _, err := sp.loadRootCertificate(input[0], input[1]); err == nil {
			t.Error("malformed root material must return error")
		}
	}
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	t.Setenv("BILLIONMAIL_HOSTNAME", "https://invalid.invalid")
	if template, err := sp.generateCertTemplate(); err == nil || template != nil {
		t.Error("invalid configured hostname must fail before certificate signing")
	}
}

func TestConsolePublicIPDiscoveryFailsBeforeCacheOrHTTP(t *testing.T) {
	calls := trapOfflineCertHTTP(t)
	original, _ := Cache.Get(Ctx, "ServerIP")
	if err := Cache.Set(Ctx, "ServerIP", "203.0.113.77", 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if original == nil || original.IsEmpty() {
			_, _ = Cache.Remove(Ctx, "ServerIP")
		} else {
			_ = Cache.Set(Ctx, "ServerIP", original.Val(), 0)
		}
	})
	for _, value := range []string{"", "false", "TRUE", "true "} {
		t.Run("disabled_"+value, func(t *testing.T) {
			t.Setenv(outboundpolicy.EnvDeliveryEnabled, value)
			if value == "" {
				_ = os.Unsetenv(outboundpolicy.EnvDeliveryEnabled)
			}
			for _, force := range []bool{false, true} {
				if ip, err := GetServerIP(force); err == nil || ip != "" {
					t.Error("console public IP must be unavailable, including a cached result")
				}
			}
			cached, _ := Cache.Get(Ctx, "ServerIP")
			if cached.String() != "203.0.113.77" {
				t.Error("console force refresh must not mutate the discovery cache")
			}
		})
	}
	if *calls != 0 {
		t.Error("console public IP lookup attempted external HTTP")
	}
}
