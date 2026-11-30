package batch_mail

import (
	"billionmail-core/internal/service/outboundpolicy"
	"context"
	"strings"
	"testing"
)

func TestB2SubmissionStopsBeforeRequestAndStorage(t *testing.T) {
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	ctx := context.Background()
	c := &ControllerV1{}
	// Nil request/context storage is intentional: console rejection must happen
	// before request dereferencing, credential reads or any queue/contact writes.
	single, err := SendSingle(ctx, nil)
	if err != nil || single.Success || single.Code != 503 || !strings.Contains(single.Msg, "禁发") {
		t.Fatalf("single submission not blocked: %+v, %v", single, err)
	}
	batch, err := c.ApiMailBatchSend(ctx, nil)
	if err != nil || batch.Success || batch.Code != 503 {
		t.Fatalf("batch submission not blocked: %+v, %v", batch, err)
	}
	test, err := c.SendTestEmail(ctx, nil)
	if err != nil || test.Success || test.Code != 503 {
		t.Fatalf("template test not blocked: %+v, %v", test, err)
	}
	created, err := c.CreateTask(ctx, nil)
	if err != nil || created.Success || created.Code != 503 {
		t.Fatalf("campaign submission not blocked: %+v, %v", created, err)
	}
	resumed, err := c.ResumeTask(ctx, nil)
	if err != nil || resumed.Success || resumed.Code != 503 {
		t.Fatalf("campaign resume not blocked: %+v, %v", resumed, err)
	}
}
