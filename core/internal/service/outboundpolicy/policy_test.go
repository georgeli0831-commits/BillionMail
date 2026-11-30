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
