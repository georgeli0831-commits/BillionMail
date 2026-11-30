package settings_test

import (
	v1 "billionmail-core/api/settings/v1"
	"billionmail-core/internal/controller/settings"
	"billionmail-core/internal/service/public"
	"context"
	"encoding/json"
	"testing"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/gcfg"
)

func TestLocalDraftCapabilityExactFlagAndLegacyOmission(t *testing.T) {
	priorLanguage := public.GetCache("language")
	public.SetCache("language", "zh", 60)
	t.Cleanup(func() {
		public.RemoveCache("language")
		if priorLanguage != nil {
			public.SetCache("language", priorLanguage, 60)
		}
	})
	prior := g.Cfg().GetAdapter()
	adapter, err := gcfg.NewAdapterContent(`{"server":{"version":"synthetic-local-ai"}}`)
	if err != nil {
		t.Fatal(err)
	}
	g.Cfg().SetAdapter(adapter)
	t.Cleanup(func() { g.Cfg().SetAdapter(prior) })
	for _, flag := range []string{"", "false", "TRUE", "malformed", "true"} {
		t.Run(flag, func(t *testing.T) {
			t.Setenv("BILLIONMAIL_LOCAL_FUNCTIONAL_ENABLED", flag)
			res, err := settings.NewV1().GetVersion(context.Background(), &v1.GetVersionReq{})
			if err != nil {
				t.Fatal(err)
			}
			wire, err := json.Marshal(res.Data)
			if err != nil {
				t.Fatal(err)
			}
			var data map[string]any
			if json.Unmarshal(wire, &data) != nil {
				t.Fatal("invalid wire")
			}
			value, present := data["local_functional_ai"]
			if present != (flag == "true") || present && value != true {
				t.Fatal("local draft capability not fail-closed", flag, value)
			}
			if data["version"] != "synthetic-local-ai" {
				t.Fatal("existing version changed")
			}
		})
	}
}
