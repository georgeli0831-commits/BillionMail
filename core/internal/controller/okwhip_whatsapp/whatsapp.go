package okwhip_whatsapp

import (
	v1 "billionmail-core/api/okwhip_whatsapp/v1"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/console"
	"billionmail-core/internal/service/okwhip/strictjson"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"billionmail-core/internal/service/okwhip/whatsappconsole"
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
	if !authz.WhatsAppAvailable() {
		r.Response.WriteStatus(http.StatusNotFound)
		return nil, nil
	}
	if r.GetCtxVar("accountId").Int64() <= 0 || !authz.HasRole(r.GetCtxVar("roles").Strings(), "admin") {
		r.Response.WriteStatus(http.StatusForbidden)
		return nil, nil
	}
	result, _, err := whatsappconsole.Execute(ctx, g.DB(), console.UIPrincipal(ctx), action, r.GetBody(), nil)
	res := &v1.Response{}
	if err == nil {
		res.Data = result
		res.SetSuccess("操作成功")
		return res, nil
	}
	res.Code = 1005
	message := "WhatsApp 人工工作区操作失败，请稍后重试"
	switch {
	case errors.Is(err, authz.ErrActionDenied), errors.Is(err, whatsapp.ErrForbidden):
		r.Response.WriteStatus(http.StatusForbidden)
		return nil, nil
	case errors.Is(err, whatsapp.ErrDisabled):
		r.Response.WriteStatus(http.StatusNotFound)
		return nil, nil
	case errors.Is(err, whatsapp.ErrConflict):
		res.Code = 1006
		message = "资料版本或操作编号冲突，请核对已保存记录后重试"
	case errors.Is(err, whatsapp.ErrNotFound):
		res.Code = 1003
		message = "记录不存在，请刷新核对公司与身份"
	case errors.Is(err, whatsapp.ErrBlocked):
		res.Code = 1009
		message = "渠道退出、身份禁联或公司禁联阻止此服务草稿，请刷新核对原因"
	case errors.Is(err, whatsapp.ErrInvalid), errors.Is(err, strictjson.ErrInvalid):
		res.Code = 1003
		message = "请求参数无效，请核对字段、时间、版本及数量限制"
	}
	res.SetError(errors.New(message))
	return res, nil
}

func (c *ControllerV1) Metadata(ctx context.Context, req *v1.MetadataReq) (*v1.Response, error) {
	return invoke(ctx, authz.WhatsAppMetadata)
}

func (c *ControllerV1) IdentitiesList(ctx context.Context, req *v1.IdentitiesListReq) (*v1.Response, error) {
	return invoke(ctx, authz.WhatsAppIdentitiesList)
}

func (c *ControllerV1) IdentitiesGet(ctx context.Context, req *v1.IdentitiesGetReq) (*v1.Response, error) {
	return invoke(ctx, authz.WhatsAppIdentitiesGet)
}

func (c *ControllerV1) IdentitiesCreate(ctx context.Context, req *v1.IdentitiesCreateReq) (*v1.Response, error) {
	return invoke(ctx, authz.WhatsAppIdentitiesCreate)
}

func (c *ControllerV1) IdentitiesUpdate(ctx context.Context, req *v1.IdentitiesUpdateReq) (*v1.Response, error) {
	return invoke(ctx, authz.WhatsAppIdentitiesUpdate)
}

func (c *ControllerV1) IdentitiesConsent(ctx context.Context, req *v1.IdentitiesConsentReq) (*v1.Response, error) {
	return invoke(ctx, authz.WhatsAppIdentitiesConsent)
}

func (c *ControllerV1) IdentitiesBlock(ctx context.Context, req *v1.IdentitiesBlockReq) (*v1.Response, error) {
	return invoke(ctx, authz.WhatsAppIdentitiesBlock)
}

func (c *ControllerV1) NotesAdd(ctx context.Context, req *v1.NotesAddReq) (*v1.Response, error) {
	return invoke(ctx, authz.WhatsAppNotesAdd)
}

func (c *ControllerV1) DraftsSave(ctx context.Context, req *v1.DraftsSaveReq) (*v1.Response, error) {
	return invoke(ctx, authz.WhatsAppDraftsSave)
}

func (c *ControllerV1) TasksSave(ctx context.Context, req *v1.TasksSaveReq) (*v1.Response, error) {
	return invoke(ctx, authz.WhatsAppTasksSave)
}

func (c *ControllerV1) TasksComplete(ctx context.Context, req *v1.TasksCompleteReq) (*v1.Response, error) {
	return invoke(ctx, authz.WhatsAppTasksComplete)
}

func (c *ControllerV1) TimelineList(ctx context.Context, req *v1.TimelineListReq) (*v1.Response, error) {
	return invoke(ctx, authz.WhatsAppTimelineList)
}

func (c *ControllerV1) DraftsList(ctx context.Context, req *v1.DraftsListReq) (*v1.Response, error) {
	return invoke(ctx, authz.WhatsAppDraftsList)
}

func (c *ControllerV1) TasksList(ctx context.Context, req *v1.TasksListReq) (*v1.Response, error) {
	return invoke(ctx, authz.WhatsAppTasksList)
}
