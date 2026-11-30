package domains

import (
	"billionmail-core/internal/service/outboundpolicy"
	"context"
	"testing"
)

func TestB2DNSBlacklistStopsBeforeRequestAndResolver(t *testing.T) {
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	res, err := (&ControllerV1{}).CheckBlacklist(context.Background(), nil)
	if err != nil || res == nil || res.Success || res.Code != 503 {
		t.Fatalf("offline manual scan accepted: %+v, %v", res, err)
	}
}
