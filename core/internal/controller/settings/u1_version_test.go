package settings_test

import (
	"billionmail-core/internal/controller/settings"
	"billionmail-core/internal/service/middlewares"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/public"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/os/gcfg"
)

func TestU1VersionCapabilityHTTPPreservesLegacyJSONWithoutDatabase(t *testing.T) {
	const path = "/api/settings/get_version"
	if authz.Exempt("GET", path) || authz.IsReadonly("GET", path) || authz.LegacyExempt(path) {
		t.Fatal("version endpoint must retain its existing protected policy")
	}
	// No database is configured. An accidental g.DB() feature lookup would panic
	// and turn the actual HTTP response into an error. Language uses its own cache.
	if gdb.IsConfigured() {
		t.Fatal("database unexpectedly configured in isolated settings test process")
	}
	previous := g.Cfg().GetAdapter()
	adapter, err := gcfg.NewAdapterContent(`{"server":{"version":"synthetic-u1-version"}}`)
	if err != nil {
		t.Fatal(err)
	}
	g.Cfg().SetAdapter(adapter)
	t.Cleanup(func() { g.Cfg().SetAdapter(previous) })
	priorLanguage := public.GetCache("language")
	public.SetCache("language", "zh", 60)
	t.Cleanup(func() {
		public.RemoveCache("language")
		if priorLanguage != nil {
			public.SetCache("language", priorLanguage, 60)
		}
	})
	server := g.Server(fmt.Sprintf("u1-version-%d", time.Now().UnixNano()))
	server.SetAddr("127.0.0.1:0")
	server.SetDumpRouterMap(false)
	server.Group("/api", func(group *ghttp.RouterGroup) {
		group.Middleware(middlewares.HandleApiResponse)
		group.Bind(settings.NewV1())
	})
	if err = server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Shutdown() })
	client := &http.Client{Timeout: 5 * time.Second}
	for _, flag := range []string{"", "false", "TRUE", "true"} {
		t.Run(flag, func(t *testing.T) {
			t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", flag)
			response, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d%s", server.GetListenedPort(), path))
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			var body struct {
				Success bool                   `json:"success"`
				Data    map[string]interface{} `json:"data"`
			}
			if err = json.NewDecoder(response.Body).Decode(&body); err != nil || response.StatusCode != 200 || !body.Success {
				t.Fatalf("HTTP get_version failed: status=%d body=%+v error=%v", response.StatusCode, body, err)
			}
			if body.Data["version"] != "synthetic-u1-version" {
				t.Fatal("version changed", body.Data)
			}
			capability, present := body.Data["okwhip_u1_enabled"]
			if present != (flag == "true") || present && capability != true {
				t.Fatalf("flag=%q capability=%v present=%t", flag, capability, present)
			}
			wantFields := 4
			if flag == "true" {
				wantFields++
			}
			if len(body.Data) != wantFields || gdb.IsConfigured() {
				t.Fatalf("legacy wire changed or database accessed: %+v", body.Data)
			}
		})
	}
}
