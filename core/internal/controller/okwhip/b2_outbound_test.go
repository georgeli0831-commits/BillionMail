package okwhip

import (
	"billionmail-core/internal/service/okwhip"
	"billionmail-core/internal/service/outboundpolicy"
	"context"
	"testing"
)

func TestB2BM1StopsBeforeItemsOrStorage(t *testing.T) {
	t.Setenv(okwhip.FeatureFlag, "true")
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	res, err := NewV1().SendMany(context.Background(), nil)
	if err != nil || res == nil || res.Success || res.Code != 503 {
		t.Fatalf("BM1 submission was not refused before processing: %+v, %v", res, err)
	}
}
