package mail_services

import (
	"billionmail-core/internal/service/outboundpolicy"
	"context"
	"testing"
)

func TestB2QueueFlushStopsBeforeDocker(t *testing.T) {
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	c := &ControllerV1{}
	all, err := c.FlushPostfixQueue(context.Background(), nil)
	if err != nil || all.Success || all.Code != 503 {
		t.Fatalf("all/domain flush not blocked: %+v, %v", all, err)
	}
	byID, err := c.FlushPostfixQueueById(context.Background(), nil)
	if err != nil || byID.Success || byID.Code != 503 {
		t.Fatalf("queue-ID flush not blocked: %+v, %v", byID, err)
	}
}
