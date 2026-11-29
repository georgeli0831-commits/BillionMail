package settings_test

import (
	v1 "billionmail-core/api/settings/v1"
	"billionmail-core/internal/controller/settings"
	"billionmail-core/internal/service/public"
	"context"
	"encoding/json"
	"testing"
)

func TestW1VersionCapabilityRequiresAllDependencies(t *testing.T) {
	prior := public.GetCache("language")
	public.SetCache("language", "zh", 60)
	t.Cleanup(func() {
		public.RemoveCache("language")
		if prior != nil {
			public.SetCache("language", prior, 60)
		}
	})
	flags := []string{"BILLIONMAIL_OKWHIP_W1_ENABLED", "BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"}
	for _, missing := range append([]string{""}, flags...) {
		t.Run(missing, func(t *testing.T) {
			for _, flag := range flags {
				t.Setenv(flag, "true")
			}
			if missing != "" {
				t.Setenv(missing, "false")
			}
			res, err := settings.NewV1().GetVersion(context.Background(), &v1.GetVersionReq{})
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(res)
			if err != nil {
				t.Fatal(err)
			}
			var body struct {
				Data map[string]any `json:"data"`
			}
			if json.Unmarshal(raw, &body) != nil {
				t.Fatal("invalid capability JSON")
			}
			value, present := body.Data["okwhip_w1_enabled"]
			if present != (missing == "") || present && value != true {
				t.Fatal("W1 capability failed closed contract")
			}
			for _, key := range []string{"waba_id", "phone_number_id", "access_token", "can_send"} {
				if _, exists := body.Data[key]; exists {
					t.Fatal("version leaked provider configuration")
				}
			}
		})
	}
}
