package okwhip_sourcing

import (
	"billionmail-core/internal/service/okwhip/mailhealth"
	"billionmail-core/internal/service/okwhip/outreach"
	"context"
	"testing"
)

func TestAdminOnlyHealthRequests(t *testing.T) {
	for _, raw := range []string{`{"admin":true}`, `{"email":"one","email":"two"}`, `{"Password":"wrong"}`, `null`} {
		if decodeHealth([]byte(raw), &mailboxRequest{}) == nil {
			t.Fatal("invalid settings accepted")
		}
	}
	for _, raw := range []string{`{"candidate":{"verified":true,"verified":false}}`, `{"candidate":{"email":"one","actor":1}}`, `{"candidate":null}`} {
		if decodeHealth([]byte(raw), &outreach.Input{}) == nil {
			t.Fatal("invalid candidate accepted")
		}
	}
	res, err := healthAdmin(context.Background(), mailhealth.Record)
	if err != nil || res.Code != 403 || res.Success {
		t.Fatal("missing session accepted")
	}
}
