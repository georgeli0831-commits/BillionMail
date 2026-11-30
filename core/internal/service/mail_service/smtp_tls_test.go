package mail_service

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRelayTLSCertificateAndAuthentication(t *testing.T) {
	t.Setenv("BILLIONMAIL_MAIL_DELIVERY_ENABLED", "true") // Isolated synthetic receiver only.
	cases := []struct {
		name, dns                                           string
		expired, unknown, noTLS, reject, implicit, failAuth bool
		method                                              string
		ok                                                  bool
	}{
		{name: "matching_STARTTLS_LOGIN", dns: "localhost", method: "LOGIN", ok: true},
		{name: "matching_STARTTLS_PLAIN", dns: "localhost", method: "PLAIN", ok: true},
		{name: "matching_STARTTLS_CRAM", dns: "localhost", method: "CRAM-MD5", ok: true},
		{name: "NONE_skips_AUTH", dns: "localhost", method: "NONE", ok: true},
		{name: "implicit_TLS_465_path", dns: "localhost", method: "LOGIN", implicit: true, ok: true},
		{name: "unknown_CA", dns: "localhost", method: "LOGIN", unknown: true},
		{name: "expired", dns: "localhost", method: "LOGIN", expired: true},
		{name: "wrong_hostname", dns: "different.invalid", method: "LOGIN"},
		{name: "STARTTLS_not_advertised", dns: "localhost", method: "LOGIN", noTLS: true},
		{name: "STARTTLS_rejected_with_AUTH_error_text", dns: "localhost", method: "NONE", reject: true},
		{name: "authentication_failure", dns: "localhost", method: "LOGIN", failAuth: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cert, ca := fixtureCertificate(t, tc.dns, tc.expired)
			if tc.unknown {
				_, ca = fixtureCertificate(t, "localhost", false)
			}
			trustFixtureCA(t, ca)
			f := newTLSFixture(t, cert, tc.implicit, func(f *smtpTLSFixture) {
				f.advertiseTLS = !tc.noTLS
				f.rejectTLS = tc.reject
				f.failAuth = tc.failAuth
			})
			sender := f.sender(t, tc.method)
			var err error
			if tc.implicit {
				err = sender.connectWithSSL()
			} else {
				err = sender.Connect()
			}
			if (err == nil) != tc.ok {
				t.Fatalf("success=%v want=%v, err=%v", err == nil, tc.ok, err)
			}
			if f.unsafeAuth.Load() != 0 {
				t.Fatal("AUTH occurred before verified TLS")
			}
			if !tc.ok && !tc.failAuth && f.auth.Load() != 0 {
				t.Fatal("credentials attempted after identity/STARTTLS failure")
			}
			if tc.method == "NONE" && f.auth.Load() != 0 {
				t.Fatal("NONE attempted AUTH")
			}
			if f.mail.Load() != 0 {
				t.Fatal("connection check submitted a mail command")
			}
			if tc.ok && tc.method != "NONE" {
				f.mu.Lock()
				methods := append([]string(nil), f.methods...)
				f.mu.Unlock()
				if len(methods) != 1 || methods[0] != tc.method {
					t.Fatalf("mechanism changed: %v", methods)
				}
			}
			if tc.ok {
				f.mu.Lock()
				defer f.mu.Unlock()
				for _, helo := range f.helos {
					if helo != "sender.example.invalid" {
						t.Fatalf("HELO not retained: %s", helo)
					}
				}
			}
		})
	}
}

func TestRelayTLSNoAuthenticationFallback(t *testing.T) {
	t.Setenv("BILLIONMAIL_MAIL_DELIVERY_ENABLED", "true")
	cert, ca := fixtureCertificate(t, "localhost", false)
	trustFixtureCA(t, ca)
	f := newTLSFixture(t, cert, false, func(f *smtpTLSFixture) { f.authMethods = "PLAIN" })
	if err := f.sender(t, "LOGIN").Connect(); err == nil {
		t.Fatal("unsupported LOGIN accepted")
	}
	if f.auth.Load() != 0 {
		t.Fatal("silently fell back to another AUTH mechanism")
	}
}

func TestRelayTLSInvalidConfiguredTrustAndSNI(t *testing.T) {
	t.Setenv("BILLIONMAIL_MAIL_DELIVERY_ENABLED", "true")
	cert, _ := fixtureCertificate(t, "localhost", false)
	f := newTLSFixture(t, cert, false)
	for _, value := range []string{filepath.Join(t.TempDir(), "missing.pem"), "relative.pem", "/tmp/trust\n-o-injection"} {
		t.Setenv(SMTPCAFileEnv, value)
		if err := f.sender(t, "LOGIN").Connect(); err == nil {
			t.Fatal("invalid trust accepted")
		}
	}
	path := filepath.Join(t.TempDir(), "empty.pem")
	if err := os.WriteFile(path, []byte("not a CA"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(SMTPCAFileEnv, path)
	if err := f.sender(t, "LOGIN").Connect(); err == nil {
		t.Fatal("invalid PEM accepted")
	}
	_, ca := fixtureCertificate(t, "localhost", false)
	trustFixtureCA(t, ca)
	sender := f.sender(t, "LOGIN")
	sender.SNI = "attacker.invalid"
	if err := sender.Connect(); err == nil {
		t.Fatal("SNI identity override accepted")
	}
	if f.auth.Load() != 0 {
		t.Fatal("invalid trust or SNI attempted authentication")
	}
}
