package subscribe_list

import (
	"billionmail-core/internal/service/outboundpolicy"
	"context"
	"testing"
)

func TestB2SubscriptionMailDoesNotReadOrQueue(t *testing.T) {
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	ctx := context.Background()
	res, err := (&ControllerV1{}).SubscribeSubmit(ctx, nil)
	if err != nil || res.Success || res.Code != 503 {
		t.Fatalf("subscription submit accepted blocked work: %+v, %v", res, err)
	}
	if !outboundpolicy.IsDisabled(SendSubscriptionMail(ctx, "", "", "", "")) || !outboundpolicy.IsDisabled(SendMail(ctx, "", "", "", "")) {
		t.Fatal("subscription or unsubscribe-notice sender bypassed the gate")
	}
}
