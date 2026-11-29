package okwhip_acquisition

import (
	v1 "billionmail-core/api/okwhip_acquisition/v1"
	"billionmail-core/internal/service/okwhip/acquisitionconsole"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/console"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/strictjson"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"billionmail-core/internal/service/okwhip/whatsappacquire"
	"context"
	"errors"
	"github.com/gogf/gf/v2/frame/g"
	"net/http"
)

type ControllerV1 struct{}

func NewV1() *ControllerV1 { return &ControllerV1{} }
func invoke(ctx context.Context, action authz.Action) (*v1.Response, error) {
	r := g.RequestFromCtx(ctx)
	if r == nil {
		return nil, nil
	}
	if !authz.WhatsAppAcquisitionAvailable() {
		r.Response.WriteStatus(http.StatusNotFound)
		return nil, nil
	}
	if r.GetCtxVar("accountId").Int64() <= 0 || !authz.HasRole(r.GetCtxVar("roles").Strings(), "admin") {
		r.Response.WriteStatus(http.StatusForbidden)
		return nil, nil
	}
	result, _, err := acquisitionconsole.Execute(ctx, g.DB(), console.UIPrincipal(ctx), action, r.GetBody(), nil)
	res := &v1.Response{}
	if err == nil {
		res.Data = result
		res.SetSuccess("操作成功")
		return res, nil
	}
	res.Code = 1005
	message := "获客操作失败，请稍后重试"
	var invalid *sourcing.ValidationError
	switch {
	case errors.Is(err, authz.ErrActionDenied), errors.Is(err, whatsapp.ErrForbidden):
		r.Response.WriteStatus(http.StatusForbidden)
		return nil, nil
	case errors.Is(err, whatsappacquire.ErrDisabled):
		r.Response.WriteStatus(http.StatusNotFound)
		return nil, nil
	case errors.Is(err, whatsappacquire.ErrConflict), errors.Is(err, whatsapp.ErrConflict), errors.Is(err, sourcing.ErrConflict):
		res.Code = 1006
		message = "公司版本或操作编号冲突，请刷新核对后重试"
	case errors.Is(err, whatsapp.ErrBlocked):
		res.Code = 1009
		message = "公司或渠道已禁联、退出，不能转入新身份"
	case errors.Is(err, strictjson.ErrInvalid), errors.Is(err, whatsapp.ErrInvalid), errors.Is(err, whatsappacquire.ErrNotFound), errors.Is(err, sourcing.ErrNotFound), errors.As(err, &invalid):
		res.Code = 1003
		message = "请求参数或来源引用无效，请刷新核对版本及筛选条件"
	}
	res.SetError(errors.New(message))
	return res, nil
}
func (c *ControllerV1) Start(ctx context.Context, req *v1.StartReq) (*v1.Response, error) {
	return invoke(ctx, authz.WhatsAppAcquisitionStart)
}
func (c *ControllerV1) Get(ctx context.Context, req *v1.GetReq) (*v1.Response, error) {
	return invoke(ctx, authz.WhatsAppAcquisitionGet)
}
func (c *ControllerV1) Results(ctx context.Context, req *v1.ResultsReq) (*v1.Response, error) {
	return invoke(ctx, authz.WhatsAppAcquisitionResults)
}
func (c *ControllerV1) Transfer(ctx context.Context, req *v1.TransferReq) (*v1.Response, error) {
	return invoke(ctx, authz.WhatsAppAcquisitionTransfer)
}
