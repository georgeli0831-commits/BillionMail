package timers

import (
	"billionmail-core/internal/service/outboundpolicy"
	"context"
	"testing"
)

func TestB2ConsoleStartNeedsNoMailServices(t *testing.T) {
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	if err := Start(context.Background()); err != nil {
		t.Fatal(err)
	}
}
