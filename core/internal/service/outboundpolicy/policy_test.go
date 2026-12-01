package outboundpolicy

import (
	"fmt"
	"testing"
)

func TestDeliveryRequiresLiteralOptIn(t *testing.T) {
	for _, value := range []string{"", "false", "TRUE", "True", "1", "yes", " true", "true ", "delivery"} {
		t.Run(fmt.Sprintf("blocked_%q", value), func(t *testing.T) {
			t.Setenv(EnvDeliveryEnabled, value)
			if Enabled() || !IsDisabled(Require()) {
				t.Fatal("non-literal/missing enablement permitted mail")
			}
		})
	}
	t.Setenv(EnvDeliveryEnabled, "true")
	if !Enabled() || Require() != nil {
		t.Fatal("explicit literal opt-in was not recognized")
	}
}

func TestDisabledErrorSurvivesWrapping(t *testing.T) {
	t.Setenv(EnvDeliveryEnabled, "false")
	err := Require()
	if !IsDisabled(fmt.Errorf("dispatch: %w", err)) || IsDisabled(nil) || IsDisabled(fmt.Errorf("ordinary SMTP error")) {
		t.Fatal("typed disabled classification is incorrect")
	}
}

func TestHTTPSCeilingNeverOpensSMTP(t *testing.T) {
	t.Cleanup(func() { SetHTTPSRoute(nil) })
	t.Setenv(EnvDeliveryEnabled, "false")
	owner := false
	SetHTTPSRoute(func() bool { return owner })
	for _, value := range []string{"", "false", "TRUE", "1", "yes", " true"} {
		t.Setenv(EnvHTTPSPermitted, value)
		owner = true
		if HTTPSPermitted() || HTTPSRouteActive() || MessagesEnabled() || !IsDisabled(RequireMessages()) || !IsDisabled(RequireHTTPS()) {
			t.Fatalf("non-literal ceiling %q permitted mail", value)
		}
	}
	t.Setenv(EnvHTTPSPermitted, "true")
	owner = false
	if HTTPSRouteActive() || MessagesEnabled() || !IsDisabled(RequireMessages()) {
		t.Fatal("ceiling alone must not enable messages while the owner switch is off")
	}
	if RequireHTTPS() != nil {
		t.Fatal("ceiling must permit the provider request gate")
	}
	owner = true
	if !HTTPSRouteActive() || !MessagesEnabled() || RequireMessages() != nil {
		t.Fatal("ceiling plus owner switch must enable the HTTPS route")
	}
	// SMTP stays closed in every HTTPS state.
	if Enabled() || !IsDisabled(Require()) {
		t.Fatal("HTTPS route opened the SMTP gate")
	}
	SetHTTPSRoute(nil)
	if HTTPSRouteActive() {
		t.Fatal("unregistered route must count as off")
	}
}
