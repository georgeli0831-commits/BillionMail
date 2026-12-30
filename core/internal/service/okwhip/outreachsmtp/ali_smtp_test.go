package outreachsmtp

import (
	"context"
	"crypto/x509"
	"net"
	"testing"
	"time"
)

func TestAliMailImplicitTLS(t *testing.T) {
	for _, tc := range []struct {
		mode             string
		probe            bool
		want             error
		auth, mail, data bool
	}{
		{"wrong-host", true, ErrTransport, false, false, false},
		{"untrusted", true, ErrTransport, false, false, false},
		{"no-auth", true, ErrAuth, false, false, false},
		{"auth-fail", true, ErrAuth, true, false, false},
		{"unexpected-prompt", true, ErrAuth, true, false, false},
		{"no-plain", true, nil, true, false, false},
		{"success", true, nil, true, false, false},
		{"auth-fail", false, ErrAuth, true, false, false},
		{"no-receipt", false, ErrUnknown, true, true, true},
		{"invalid-address", false, ErrHardBounce, true, true, false},
		{"ali-frequency", false, ErrAliFrequency, true, true, false},
		{"ali-auth-limit", false, ErrAliFrequency, true, false, false},
		{"ali-policy-over-address", false, ErrAliSpam, true, true, false},
		{"ali-after-data", false, ErrAliSpam, true, true, true},
		{"ali-other", false, ErrRejected, true, true, false},
		{"ali-echo", false, ErrRejected, true, true, false},
		{"success", false, nil, true, true, true},
		{"no-plain", false, nil, true, true, true},
	} {
		kind := "submit"
		if tc.probe {
			kind = "check"
		}
		t.Run(kind+"/"+tc.mode, func(t *testing.T) {
			m := sample(t)
			t.Setenv(AliEnabledEnv, "true")
			var err error
			m.Credential, err = SealFor(ProviderAliyun, m.Email, testPassword)
			if err != nil {
				t.Fatal(err)
			}
			name := "smtp.qiye.aliyun.com"
			if tc.mode == "wrong-host" {
				name = host
			}
			cert, roots := fixtureCertificate(t, name)
			if tc.mode == "untrusted" {
				roots = x509.NewCertPool()
			}
			result := make(chan receipt, 1)
			called := false
			dial := func(_ context.Context, network, target string) (net.Conn, error) {
				if called || network != "tcp" || target != "smtp.qiye.aliyun.com:465" {
					t.Fatal("unexpected route or retry")
				}
				called = true
				client, server := net.Pipe()
				go func() { result <- runMailSink(server, cert, tc.mode, true) }()
				return client, nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if tc.probe {
				t.Setenv(EnabledEnv, "false")
				t.Setenv("OKWHIP_AB_TEST_RECIPIENTS", "locked")
				err = checkSMTP(ctx, dial, m.Email, m.Credential, roots)
			} else {
				err = send(ctx, dial, m, roots)
			}
			if !called || err != tc.want {
				t.Fatalf("unexpected dial or SMTP result: called=%v, error=%v", called, err)
			}
			r := <-result
			if r.auth != tc.auth || r.mail != tc.mail || r.rcpt != tc.mail || (len(r.body) > 0) != tc.data || (r.auth && !r.secure) || (tc.want == nil && !r.quit) {
				t.Fatalf("TLS=%v AUTH=%v MAIL=%v RCPT=%v DATA=%v QUIT=%v", r.secure, r.auth, r.mail, r.rcpt, len(r.body) > 0, r.quit)
			}
			if tc.data && tc.want == nil {
				checkWire(t, m, r.body)
			}
		})
	}
}

func TestAliMailGatesBeforeDial(t *testing.T) {
	m := sample(t)
	workspace := m.Credential
	var err error
	m.Credential, err = SealFor(ProviderAliyun, m.Email, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	dial := func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("unexpected connection")
		return nil, nil
	}
	ctx := context.Background()
	t.Setenv(AliEnabledEnv, "false")
	if Send(ctx, dial, m) != ErrDisabled || CheckSMTP(ctx, dial, m.Email, m.Credential) != ErrDisabled {
		t.Fatal("AliMail disabled mode not enforced")
	}
	t.Setenv(AliEnabledEnv, "true")
	if CheckSMTP(ctx, nil, m.Email, m.Credential) != ErrDisabled || CheckSMTP(ctx, dial, m.Email, workspace) != ErrCredential ||
		CheckSMTP(ctx, dial, "other@"+Domain, m.Credential) != ErrCredential {
		t.Fatal("credentials or broker gate bypassed")
	}
	t.Setenv("OKWHIP_AB_TEST_RECIPIENTS", "locked")
	if Send(ctx, dial, m) != ErrDisabled {
		t.Fatal("AliMail bypassed A/B lock")
	}
	t.Setenv("OKWHIP_AB_TEST_RECIPIENTS", "")
	t.Setenv(EnabledEnv, "false")
	if Send(ctx, dial, m) != ErrDisabled {
		t.Fatal("AliMail bypassed delivery gate")
	}
}
