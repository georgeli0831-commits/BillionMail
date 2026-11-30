package domains

import (
	"billionmail-core/internal/service/outboundpolicy"
	"context"
	"testing"
)

func TestB2BlacklistAlertDoesNotLoadCredentials(t *testing.T) {
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	ctx := context.Background()
	sendBlacklistAlert(ctx, "", "", nil)
	if settings, err := loadBlacklistAlertSettingsForAlert(); settings != nil || !outboundpolicy.IsDisabled(err) {
		t.Fatalf("blocked alert loaded credential settings: %+v, %v", settings, err)
	}
	if !outboundpolicy.IsDisabled(sendAlertEmail(ctx, nil, "", "")) {
		t.Fatal("direct alert send was not blocked")
	}
}
