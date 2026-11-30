package mail_boxes

import (
	"billionmail-core/internal/service/outboundpolicy"
	"context"
	"testing"
)

func TestB2QuotaAlertDoesNotReadOrMarkSent(t *testing.T) {
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	count := func() int {
		n := 0
		quotaAlertCache.Range(func(_, _ interface{}) bool { n++; return true })
		return n
	}
	before := count()
	CheckMailboxesQuotaAlerts(context.Background())
	if count() != before {
		t.Fatal("blocked quota alert changed sent bookkeeping")
	}
	if !outboundpolicy.IsDisabled(sendQuotaAlertEmail(context.Background(), quotaAlertTarget{})) {
		t.Fatal("direct quota alert was not blocked")
	}
}
