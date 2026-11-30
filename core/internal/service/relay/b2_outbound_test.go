package relay

import (
	"billionmail-core/internal/service/outboundpolicy"
	"context"
	"strings"
	"testing"
)

func TestB2RelayChecksBypassCacheAndStorageWhileBlocked(t *testing.T) {
	ctx := context.Background()
	options := SmtpTestOptions{AuthMethod: "LOGIN"}
	key := smtpConnectionCacheKey("synthetic.invalid", "587", "fixture-user", "fixture-password", options)
	if err := smtpStatusCache.Set(ctx, key, &SmtpConnectionStatus{Status: true, Msg: "synthetic cached success"}, smtpStatusCacheExpire); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = smtpStatusCache.Remove(ctx, key) })
	for _, flag := range []string{"", "false", "TRUE", " true "} {
		t.Run(flag, func(t *testing.T) {
			t.Setenv(outboundpolicy.EnvDeliveryEnabled, flag)
			result := TestSmtpConnectionWithOptions("unresolvable.invalid", "587", "fixture-user", "fixture-password", options)
			if result.Success || !strings.Contains(result.Message, "禁发") {
				t.Fatal("manual probe not blocked")
			}
			status := CheckSmtpConnection(ctx, "synthetic.invalid", "587", "fixture-user", "fixture-password", options)
			if status.Status || !strings.Contains(status.Msg, "禁发") {
				t.Fatal("blocked relay reused cached success")
			}
			UpdateRelayStatus(ctx) // No DB configured: policy must precede the query.
		})
	}
}
