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

func TestB2DNSBlacklistScanDoesNotRecordCleanResult(t *testing.T) {
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	result, err := IsDomainBlacklisted(context.Background(), "192.0.2.1", "synthetic.invalid", nil)
	if result != nil || err == nil {
		t.Fatal("offline scan produced a result instead of unavailable")
	}
}
