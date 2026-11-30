package settings

import (
	"billionmail-core/internal/service/outboundpolicy"
	"context"
	"testing"
)

func TestB2BlacklistSetupDoesNotTestSendOrPersist(t *testing.T) {
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	ctx := context.Background()
	res, err := (&ControllerV1{}).SetBlacklistAlertSettings(ctx, nil)
	if err != nil || res.Success || res.Code != 503 {
		t.Fatalf("alert setup was not blocked before credentials/files: %+v, %v", res, err)
	}
	if !outboundpolicy.IsDisabled(testSMTPConnectionWithRelay(ctx, nil)) || !outboundpolicy.IsDisabled(sendTestEmailWithMailService(ctx, nil)) {
		t.Fatal("operational test helper bypassed the gate")
	}
}
