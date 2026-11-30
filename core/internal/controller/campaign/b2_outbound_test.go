package campaign

import (
	"billionmail-core/internal/service/outboundpolicy"
	"context"
	"testing"
)

func TestB2CampaignConfirmationStopsBeforeCredentials(t *testing.T) {
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	if !outboundpolicy.IsDisabled(sendConfirmationEmail(context.Background(), "recipient@example.invalid", "synthetic")) {
		t.Fatal("campaign form confirmation did not stop before credentials")
	}
}
