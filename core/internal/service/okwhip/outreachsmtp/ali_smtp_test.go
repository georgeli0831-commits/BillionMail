package outreachsmtp

import (
	"context"
	"crypto/x509"
	"net"
	"net/textproto"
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
		{"temporary", false, ErrRecipientRejected, true, true, false},
		{"mailbox-full", false, ErrRecipientRejected, true, true, false},
		{"data-refused", false, ErrRejected, true, true, true},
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

func TestAliRecipientRejection(t *testing.T) {
	for _, tc := range []struct {
		code int
		msg  string
		want error
	}{
		{550, "5.1.1 unknown user", ErrHardBounce},
		{550, "5.1.2 domain not found", ErrHardBounce},
		{553, "5.1.3 bad destination mailbox address syntax", ErrRecipientRejected},
		{450, "4.2.1 mailbox temporarily disabled", ErrRecipientRejected},
		{450, "recipient temporarily unavailable", ErrRecipientRejected},
		{552, "<spam@example.invalid> mailbox full", ErrRecipientRejected},
		{550, "5.7.1 message refused by the recipient", ErrRecipientRejected},
		{550, "收件人拒收", ErrRecipientRejected},
		{530, "5.7.0 Authentication required", ErrAuth},
		{535, "5.2.2 invalid credentials", ErrAuth},
		{550, "5.1.1 ESO_LOCAL_SPAM: refused by recipient", ErrAliSpam},
		{550, "5.1.1 ESO_LOCAL_SPAM:<ESO_FRECTRL@example.invalid>", ErrAliSpam},
		{552, "5.2.2 <ESO_LOCAL_SPAM@example.invalid> mailbox full", ErrRecipientRejected},
		{550, "5.7.1 <ESO_LOCAL_SPAM@example.invalid> unknown", ErrRejected},
		{451, "4.2.2 ESO_FRECTRL: quota exceeded", ErrAliFrequency},
		{550, "5.1.1 sender not authorized", ErrRejected},
		{452, "4.2.2 daily sending quota exceeded", ErrRejected},
		{451, "4.2.0 try later", ErrRejected},
		{550, "5.2.1 account disabled", ErrRejected},
		{421, "4.2.2 service unavailable", ErrRejected},
		{550, "5.7.1 policy block", ErrRejected},
		{550, "5.7.1 recipient address rejected: access denied", ErrRejected},
		{550, "5.1.8 bad sender address", ErrRejected},
		{550, "unclassified rejection", ErrRejected},
		{451, "try again later", ErrRejected},
		{451, "5.2.2 full", ErrRejected},
	} {
		if got := aliRecipientRejection(&textproto.Error{Code: tc.code, Msg: tc.msg}); got != tc.want {
			t.Errorf("%d %q: got %v, want %v", tc.code, tc.msg, got, tc.want)
		}
	}
	if got := aliRecipientRejection(context.DeadlineExceeded); got != ErrTransport {
		t.Fatalf("lost RCPT reply was treated as a refusal: %v", got)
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
