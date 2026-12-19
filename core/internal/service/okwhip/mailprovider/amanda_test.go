package mailprovider

import (
	"context"
	"net/http"
	"testing"

	"billionmail-core/internal/service/outboundpolicy"
)

func TestAmandaKeepsResendLocked(t *testing.T) {
	// Even a configured HTTPS provider must not inherit permission to send
	// when the owner removes the five-address cohort to switch to Amanda.
	isolate(t)
	t.Setenv(outboundpolicy.EnvHTTPSPermitted, "true")
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", "true")
	if _, err := SaveSettings(SettingsInput{Enabled: true, APIKey: key, Domains: []string{"supplier.example"}}); err != nil {
		t.Fatal(err)
	}
	old := newHTTPClient
	t.Cleanup(func() { newHTTPClient = old })
	newHTTPClient = func() (*http.Client, error) {
		t.Fatal("Amanda mode reached the Resend client")
		return nil, ErrDisabled
	}
	const cohort = "one@example.invalid,two@example.invalid,three@example.invalid,four@example.invalid,five@example.invalid"
	m := Mail{From: "staff@supplier.example", To: []string{"one@example.invalid"}, Subject: "Requested product sheet", Text: "Synthetic request", IdempotencyKey: "test-only"}
	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := build(cfg, m); err != nil {
		t.Fatalf("ordinary fixture would already be blocked: %v", err)
	}
	t.Setenv(amandaSwitch, "true")
	for _, value := range []string{cohort, "invalid", ""} {
		t.Setenv(abTestRecipientEnv, value)
		if !ABTestRestricted() {
			t.Fatal("unrestricted Resend in Amanda mode")
		}
		if members, err := ABTestCohort(); err == nil || len(members) != 0 {
			t.Fatal("self-test cohort remained usable in Amanda mode")
		}
		if requireABTestEnvelope(true, true, m.To) == nil || requireABTestEnvelope(false, false, m.To) == nil {
			t.Fatal("managed or direct Resend mail accepted in Amanda mode")
		}
		if _, err := Deliver(context.Background(), m); !outboundpolicy.IsDisabled(err) {
			t.Fatalf("expected Resend to remain disabled: %v", err)
		}
	}
	t.Setenv(amandaSwitch, "false")
	if ABTestRestricted() || requireABTestEnvelope(false, false, m.To) != nil {
		t.Fatal("ordinary HTTPS provider policy not restored after Amanda disabled")
	}
	t.Setenv(abTestRecipientEnv, cohort)
	if !ABTestRestricted() || requireABTestEnvelope(true, true, m.To) != nil || requireABTestEnvelope(false, false, m.To) == nil {
		t.Fatal("ordinary five-address test restrictions changed")
	}
}
