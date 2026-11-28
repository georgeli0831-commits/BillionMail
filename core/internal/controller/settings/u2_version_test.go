package settings_test

import (
	"context"
	"encoding/json"
	"testing"

	"billionmail-core/api/settings/v1"
	"billionmail-core/internal/controller/settings"
	"billionmail-core/internal/service/public"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/gcfg"
)

func TestU2VersionCapabilityIsIssuanceOnly(t *testing.T) {
	previous := g.Cfg().GetAdapter()
	adapter, err := gcfg.NewAdapterContent(`{"server":{"version":"synthetic-u2-version"}}`)
	if err != nil {
		t.Fatal(err)
	}
	g.Cfg().SetAdapter(adapter)
	t.Cleanup(func() { g.Cfg().SetAdapter(previous) })
	prior := public.GetCache("language")
	public.SetCache("language", "zh", 60)
	t.Cleanup(func() {
		public.RemoveCache("language")
		if prior != nil {
			public.SetCache("language", prior, 60)
		}
	})
	for _, flag := range []string{"", "false", "TRUE", "true"} {
		t.Run(flag, func(t *testing.T) {
			t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", flag)
			t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "false")
			t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "false")
			response, err := settings.NewV1().GetVersion(context.Background(), &v1.GetVersionReq{})
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(response.Data)
			if err != nil {
				t.Fatal(err)
			}
			var data map[string]interface{}
			if err = json.Unmarshal(raw, &data); err != nil {
				t.Fatal(err)
			}
			value, present := data["okwhip_u2_enabled"]
			if present != (flag == "true") || present && value != true {
				t.Fatal("capability does not reflect exact issuance flag")
			}
			want := 4
			if flag == "true" {
				want++
			}
			if len(data) != want {
				t.Fatal("off changed original version wire")
			}
		})
	}
}
