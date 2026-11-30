package relay

import (
	"billionmail-core/internal/service/outboundpolicy"
	"context"
	"testing"
)

func TestB2ManualSMTPTestStopsBeforeRequestAndProbe(t *testing.T) {
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	res, err := (&ControllerV1{}).TestSmtpConnection(context.Background(), nil)
	if err != nil || res == nil || res.Success || res.Code != 503 || res.Msg == "" {
		t.Fatalf("blocked manual test accepted: %+v, %v", res, err)
	}
}
