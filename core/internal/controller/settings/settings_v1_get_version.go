package settings

import (
	"billionmail-core/internal/service/brokerhttp"
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingai"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	"billionmail-core/internal/service/public"
	"context"
	"github.com/gogf/gf/v2/frame/g"

	"billionmail-core/api/settings/v1"
)

func (c *ControllerV1) GetVersion(ctx context.Context, req *v1.GetVersionReq) (res *v1.GetVersionRes, err error) {
	res = &v1.GetVersionRes{}

	res.Data.Version = g.Cfg().MustGet(ctx, "server.version", "0.1").String()
	if brokerhttp.Enabled() {
		enabled := true
		res.Data.LocalFunctionalAI = &enabled
	}
	if authz.WhatsAppAcquisitionAvailable() {
		enabled := true
		res.Data.OkwhipW2Enabled = &enabled
	}
	if authz.WhatsAppAvailable() {
		enabled := true
		res.Data.OkwhipW1Enabled = &enabled
	}
	if sourcingai.Enabled() {
		enabled := true
		res.Data.OkwhipU5Enabled = &enabled
	}
	if sourcingsearch.Enabled() {
		enabled := true
		res.Data.OkwhipSearchEnabled = &enabled
	}
	if sourcing.Enabled() {
		enabled := true
		res.Data.OkwhipU3Enabled = &enabled
	}
	if suppression.Enabled() {
		enabled := true
		res.Data.OkwhipU1Enabled = &enabled
	}

	if unsubscribe.Enabled() {
		enabled := true
		res.Data.OkwhipU2Enabled = &enabled
	}

	res.SetSuccess(public.LangCtx(ctx, "Success"))
	if agent.Enabled() {
		enabled := true
		res.Data.OkwhipMCPEnabled = &enabled
	}

	return
}
