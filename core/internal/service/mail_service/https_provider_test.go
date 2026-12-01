package mail_service

// Okwhip modification, 2026-12-01: with the HTTPS provider switched on, the
// sender never dials SMTP and maps the composed message onto the provider.

import (
	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/internal/service/outboundpolicy"
	"context"
	"errors"
	"strings"
	"testing"
)

func withProvider(t *testing.T, active bool, deliver func(context.Context, mailprovider.Mail) (mailprovider.Result, error)) {
	t.Helper()
	oldActive, oldDeliver := httpsProviderActive, httpsDeliver
	httpsProviderActive = func() bool { return active }
	httpsDeliver = deliver
	t.Cleanup(func() { httpsProviderActive, httpsDeliver = oldActive, oldDeliver })
}

func TestHTTPSProviderReplacesSMTPWithoutFallback(t *testing.T) {
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "true")
	var got []mailprovider.Mail
	withProvider(t, true, func(_ context.Context, m mailprovider.Mail) (mailprovider.Result, error) {
		got = append(got, m)
		return mailprovider.Result{ID: "synthetic"}, nil
	})
	// An unroutable SMTP host: any SMTP attempt would fail the send.
	sender := &EmailSender{Email: "sales@example.com", UserName: "sales@example.com", Host: "smtp.invalid", Port: "25", Password: "x"}
	message := NewMessage("报价 Quote", "<p>Hi</p>")
	message.SetRealName("销售 Sales")
	message.SetHeaders(map[string]string{"List-Unsubscribe": "<https://example.com/u>", "list-unsubscribe-post": "List-Unsubscribe=One-Click",
		"X-Campaign": "7", "Reply-To": "reply@example.com", "Bcc": "hidden@example.org", "Message-ID": "<1.abc@example.com>"})
	if err := sender.Send(message, []string{"buyer@example.org"}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || sender.connected || sender.client != nil {
		t.Fatalf("provider calls %d, smtp connected %v", len(got), sender.connected)
	}
	m := got[0]
	if m.Subject != "报价 Quote" || m.HTML != "<p>Hi</p>" || m.Text != "" || m.ReplyTo != "reply@example.com" || !strings.Contains(m.From, "sales@example.com") {
		t.Fatalf("mapped %+v", m)
	}
	if m.Headers["List-Unsubscribe"] == "" || m.Headers["List-Unsubscribe-Post"] == "" || m.Headers["X-Campaign"] != "7" || len(m.Headers) != 3 {
		t.Fatalf("headers %v", m.Headers)
	}
	again := NewMessage("报价 Quote", "<p>Hi</p>")
	again.SetMessageID("<1.abc@example.com>")
	_ = sender.Send(again, []string{"buyer@example.org"})
	if got[1].IdempotencyKey != m.IdempotencyKey || !strings.HasPrefix(m.IdempotencyKey, "bm-") {
		t.Fatal("same Message-ID and recipients must reuse the idempotency key")
	}

	spoof := NewMessage("x", "y")
	spoof.SetHeader("From", "Boss <ceo@other.example>")
	if err := sender.Send(spoof, []string{"buyer@example.org"}); !errors.Is(err, mailprovider.ErrSender) || len(got) != 2 {
		t.Fatalf("From override to another mailbox: %v", err)
	}
	plain := NewMessage("t", "plain body")
	plain.SetHeader("Content-Type", "text/plain; charset=utf-8")
	_ = sender.Send(plain, []string{"buyer@example.org"})
	if got[2].Text != "plain body" || got[2].HTML != "" {
		t.Fatalf("plain text mapping %+v", got[2])
	}
}

func TestHTTPSProviderKeepsDisabledAndGuardSemantics(t *testing.T) {
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "true")
	calls := 0
	withProvider(t, true, func(context.Context, mailprovider.Mail) (mailprovider.Result, error) {
		calls++
		return mailprovider.Result{}, errors.New("not started: " + (&outboundpolicy.DisabledError{}).Error())
	})
	sender := &EmailSender{Email: "sales@example.com", Host: "smtp.invalid", Port: "25"}
	blocked := errors.New("suppressed")
	if err := sender.sendWithGuard(NewMessage("t", "c"), []string{"a@example.org"}, func() error { return blocked }); !errors.Is(err, blocked) || calls != 0 {
		t.Fatalf("guard must run before the provider: %v calls=%d", err, calls)
	}
	withProvider(t, true, func(context.Context, mailprovider.Mail) (mailprovider.Result, error) {
		calls++
		return mailprovider.Result{}, &outboundpolicy.DisabledError{}
	})
	if err := sender.Send(NewMessage("t", "c"), []string{"a@example.org"}); !outboundpolicy.IsDisabled(err) || calls != 1 {
		t.Fatalf("not-started provider error must stay disabled/pending: %v", err)
	}
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	if err := sender.Send(NewMessage("t", "c"), []string{"a@example.org"}); !outboundpolicy.IsDisabled(err) || calls != 1 {
		t.Fatal("delivery gate must stop before the provider")
	}
}

func TestHTTPSProviderCarriesDispatchIdentity(t *testing.T) {
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "true")
	var got mailprovider.Mail
	withProvider(t, true, func(_ context.Context, m mailprovider.Mail) (mailprovider.Result, error) {
		got = m
		return mailprovider.Result{ID: "synthetic"}, nil
	})
	sender := &EmailSender{Email: "sales@example.com", Host: "smtp.invalid", Port: "25"}
	message := NewMessage("t", "<p>c</p>")
	message.SetMessageID("<9.reserved@example.com>")
	message.DispatchKey = "campaign:7:42"
	if err := sender.Send(message, []string{"a@example.org"}); err != nil {
		t.Fatal(err)
	}
	if got.DispatchKey != "campaign:7:42" || got.MessageID != "<9.reserved@example.com>" {
		t.Fatalf("dispatch identity not carried: %+v", got)
	}
	if _, leaked := got.Headers["DispatchKey"]; leaked {
		t.Fatal("dispatch key must never become a header")
	}
}

// Production shape: legacy SMTP flag false, HTTPS ceiling true.
func TestHTTPSOnlyModeSendsWithoutOpeningSMTP(t *testing.T) {
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	t.Setenv(outboundpolicy.EnvHTTPSPermitted, "true")
	owner := true
	outboundpolicy.SetHTTPSRoute(func() bool { return owner })
	t.Cleanup(func() { outboundpolicy.SetHTTPSRoute(nil) })
	calls := 0
	withProvider(t, true, func(context.Context, mailprovider.Mail) (mailprovider.Result, error) {
		calls++
		return mailprovider.Result{ID: "synthetic"}, nil
	})
	sender, err := NewEmailSenderWithLocal("sales@example.com")
	if err != nil || sender.Password != "" || sender.Email != "sales@example.com" {
		t.Fatalf("HTTPS sender must not read SMTP credentials: %v", err)
	}
	if err := sender.Send(NewMessage("t", "<p>c</p>"), []string{"a@example.org"}); err != nil || calls != 1 || sender.connected {
		t.Fatalf("HTTPS-only send: %v calls=%d smtp=%v", err, calls, sender.connected)
	}
	if err := sender.Connect(); !outboundpolicy.IsDisabled(err) {
		t.Fatal("SMTP connect must stay blocked in HTTPS-only mode")
	}
	owner = false
	if err := sender.Send(NewMessage("t", "c"), []string{"a@example.org"}); !outboundpolicy.IsDisabled(err) || calls != 1 {
		t.Fatalf("owner switch off must keep the message pending: %v", err)
	}
	if _, err := NewEmailSenderWithLocal("sales@example.com"); !outboundpolicy.IsDisabled(err) {
		t.Fatal("owner switch off must refuse a sender")
	}
	owner = true
	t.Setenv(outboundpolicy.EnvHTTPSPermitted, "false")
	if err := sender.Send(NewMessage("t", "c"), []string{"a@example.org"}); !outboundpolicy.IsDisabled(err) || calls != 1 {
		t.Fatal("without the ceiling the provider must not be reached")
	}
	// Provider off: the legacy SMTP path keeps its hard gate.
	t.Setenv(outboundpolicy.EnvHTTPSPermitted, "true")
	withProvider(t, false, func(context.Context, mailprovider.Mail) (mailprovider.Result, error) {
		calls++
		return mailprovider.Result{}, nil
	})
	if err := sender.Send(NewMessage("t", "c"), []string{"a@example.org"}); !outboundpolicy.IsDisabled(err) || calls != 1 || sender.connected {
		t.Fatal("SMTP must stay hard-off when the provider is off")
	}
}
