package public

import (
	"billionmail-core/internal/service/okwhip/authz"
	"testing"
)

func TestU0DefaultLanguageRouteBoundariesMatchAPIKeyCatalog(t *testing.T) {
	for _, flag := range []string{"", "false", "TRUE", "true"} {
		t.Setenv("BILLIONMAIL_OKWHIP_BM1_ENABLED", flag)
		expected := map[authz.Endpoint]bool{
			{Method: "POST", Path: "/api/batch_mail/api/send"}:       true,
			{Method: "POST", Path: "/api/batch_mail/api/batch_send"}: true,
		}
		if flag == "true" {
			expected[authz.Endpoint{Method: "POST", Path: "/api/okwhip/v1/send_many"}] = true
		}
		for _, endpoint := range authz.PublicEndpoints() {
			want := "zh"
			if expected[endpoint] {
				want = "en"
				delete(expected, endpoint)
			}
			if got := defaultContextLanguage(endpoint.Method, endpoint.Path); got != want {
				t.Fatalf("BM1=%q public endpoint %+v default=%q want=%q", flag, endpoint, got, want)
			}
		}
		if len(expected) != 0 {
			t.Fatal("English fallback route absent from actual API-key catalog", expected)
		}
		for _, endpoint := range []authz.Endpoint{
			{Method: "GET", Path: "/api/batch_mail/api/send"},
			{Method: "POST", Path: "/api/batch_mail/api/send/extra"},
			{Method: "POST", Path: "/api/batch_mail/api/batch_send/"},
			{Method: "POST", Path: "/api/okwhip/v1/send_many/extra"},
			{Method: "GET", Path: "/api/settings/get_version"},
			{Method: "POST", Path: "/api/settings/set_system_config"},
			{Method: "POST", Path: "/api/batch_mail/task/send_test"},
		} {
			if got := defaultContextLanguage(endpoint.Method, endpoint.Path); got != "zh" {
				t.Fatalf("non-key console route gained English fallback: %+v %q", endpoint, got)
			}
		}
		if flag != "true" && defaultContextLanguage("POST", "/api/okwhip/v1/send_many") != "zh" {
			t.Fatal("disabled BM1 retained English send_many fallback")
		}
	}
}
