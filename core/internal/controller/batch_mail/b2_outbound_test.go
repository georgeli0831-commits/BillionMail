package batch_mail

import (
	v1 "billionmail-core/api/batch_mail/v1"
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

// Okwhip modification, 2026-12-01: with SMTP off, the HTTPS ceiling set and
// the owner switch on, the template test entry passes the message gate (it is
// no longer refused by the SMTP-only gate).
func TestTemplateTestUsesTheMessageGate(t *testing.T) {
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	t.Setenv(outboundpolicy.EnvHTTPSPermitted, "true")
	outboundpolicy.SetHTTPSRoute(func() bool { return false })
	t.Cleanup(func() { outboundpolicy.SetHTTPSRoute(nil) })
	c := &ControllerV1{}
	if res, err := c.SendTestEmail(context.Background(), nil); err != nil || res.Code != 503 {
		t.Fatalf("owner switch off must still refuse at the gate: %+v %v", res, err)
	}
	outboundpolicy.SetHTTPSRoute(func() bool { return true })
	defer func() { _ = recover() }() // a nil request past the gate is expected to stop later
	res, _ := c.SendTestEmail(context.Background(), &v1.SendTestEmailReq{Addresser: "sales@example.com", Recipient: "buyer@example.org", Subject: "t", TemplateId: 1})
	if res != nil && res.Code == 503 {
		t.Fatalf("HTTPS route must pass the template test gate: %+v", res)
	}
}
