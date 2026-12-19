package okwhip_sourcing

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/strictjson"
	"github.com/gogf/gf/v2/net/ghttp"
)

func TestABCloseAdminBrowserOnly(t *testing.T) {
	res, err := (&ControllerV1{}).MailABClose(context.Background(), nil)
	if err != nil || res.Code != http.StatusForbidden || res.Success {
		t.Fatal("missing admin session accepted")
	}
	const origin = "https://console.fixture.invalid"
	t.Setenv("BILLIONMAIL_OKWHIP_PUBLIC_URL", origin)
	req := &ghttp.Request{Request: httptest.NewRequest(http.MethodPost, origin+"/api/okwhip/v1/sourcing/batches/mail_ab_close", nil)}
	req.Header.Set("X-Okwhip-Login", "1")
	req.Header.Set("Origin", origin)
	req.Header.Set("Content-Type", "application/json")
	if !abSameOriginJSON(req) {
		t.Fatal("valid same-origin JSON rejected")
	}
	for name, value := range map[string]string{"Origin": "https://other.fixture.invalid", "Sec-Fetch-Site": "cross-site", "X-Okwhip-Login": "", "Content-Type": "text/plain"} {
		invalid := &ghttp.Request{Request: req.Request.Clone(context.Background())}
		invalid.Header.Set(name, value)
		if abSameOriginJSON(invalid) {
			t.Fatalf("accepted invalid %s", name)
		}
	}
}

func TestABCloseExactFields(t *testing.T) {
	var request bulkmail.ABCloseInput
	if err := strictjson.Decode([]byte(`{"run_id":7,"confirmed":true}`), &request); err != nil || request.RunID != 7 || !request.Confirmed {
		t.Fatalf("valid close request rejected: %v", err)
	}
	for _, raw := range []string{
		`{"run_id":7,"confirmed":true,"actor":9}`, `{"run_id":7,"Confirmed":true}`,
		`{"run_id":7,"confirmed":false,"confirmed":true}`, `{"run_id":7,"confirmed":"true"}`,
		`{"run_id":7,"confirmed":null}`, `{"run_id":7,"confirmed":true}{}`,
	} {
		if strictjson.Decode([]byte(raw), &bulkmail.ABCloseInput{}) == nil {
			t.Fatal("invalid close request accepted")
		}
	}
}

func TestABPrepareExactScope(t *testing.T) {
	var input bulkmail.ABPrepareInput
	if err := strictjson.Decode([]byte(`{"a_only":true}`), &input); err != nil || !input.AOnly {
		t.Fatalf("A-only flag missing from prepare: %v", err)
	}
	for _, raw := range []string{`{"a_only":null}`, `{"aOnly":true}`, `{"a_only":true,"a_only":false}`, `{"a_only":1}`} {
		if strictjson.Decode([]byte(raw), &bulkmail.ABPrepareInput{}) == nil {
			t.Fatal("ambiguous consent scope accepted")
		}
	}
}
