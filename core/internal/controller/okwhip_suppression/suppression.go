package okwhip_suppression

import (
	v1 "billionmail-core/api/okwhip_suppression/v1"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/console"
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gogf/gf/v2/frame/g"
)

type ControllerV1 struct{}

func NewV1() *ControllerV1 { return &ControllerV1{} }

func owner(ctx context.Context) (suppression.Actor, error) {
	if !suppression.Enabled() || !authz.Enabled() {
		return suppression.Actor{}, suppression.ErrDisabled
	}
	request := g.RequestFromCtx(ctx)
	if request == nil || request.GetCtxVar("accountId").Int64() <= 0 || !authz.HasRole(request.GetCtxVar("roles").Strings(), "admin") {
		return suppression.Actor{}, errors.New("administrator access required")
	}
	return suppression.Actor{ID: request.GetCtxVar("accountId").Int64()}, nil
}

func decode(ctx context.Context, target interface{}, max int) error {
	request := g.RequestFromCtx(ctx)
	if request == nil || len(request.GetBody()) > max || json.Unmarshal(request.GetBody(), target) != nil {
		return &suppression.ValidationError{Message: "请求 JSON 格式无效或超过大小限制"}
	}
	return nil
}

func response(data interface{}, err error) *v1.Response {
	result := &v1.Response{}
	if err != nil {
		result.Code = 1005
		message := "禁止联系名单操作失败，请稍后重试"
		var invalid *suppression.ValidationError
		if errors.As(err, &invalid) || suppression.IsRecipientError(err) {
			result.Code, message = 1003, "请求参数无效，请检查输入；同一个操作编号须对应相同内容"
		}
		result.SetError(errors.New(message))
		return result
	}
	result.Data = data
	result.SetSuccess("操作成功")
	return result
}

func authorize(ctx context.Context) (suppression.Actor, bool) {
	actor, err := owner(ctx)
	if err == nil {
		return actor, true
	}
	if request := g.RequestFromCtx(ctx); request != nil {
		status := http.StatusForbidden
		if errors.Is(err, suppression.ErrDisabled) {
			status = http.StatusNotFound
		}
		request.Response.WriteStatus(status)
	}
	return actor, false
}

func (c *ControllerV1) List(ctx context.Context, req *v1.ListReq) (*v1.Response, error) {
	if _, ok := authorize(ctx); !ok {
		return nil, nil
	}
	page, err := console.New(g.DB()).ListSuppressions(ctx, console.UIPrincipal(ctx), req.Query, req.Limit, req.Offset)
	return response(page, err), nil
}

func (c *ControllerV1) Add(ctx context.Context, req *v1.AddReq) (*v1.Response, error) {
	_, ok := authorize(ctx)
	if !ok {
		return nil, nil
	}
	if err := decode(ctx, req, 4096); err != nil {
		return response(nil, err), nil
	}
	entry, err := console.New(g.DB()).AddSuppression(ctx, console.UIPrincipal(ctx), req.Input, req.IdempotencyKey, nil)
	return response(entry, err), nil
}

func (c *ControllerV1) Remove(ctx context.Context, req *v1.RemoveReq) (*v1.Response, error) {
	_, ok := authorize(ctx)
	if !ok {
		return nil, nil
	}
	if err := decode(ctx, req, 4096); err != nil {
		return response(nil, err), nil
	}
	result, err := console.New(g.DB()).RemoveSuppression(ctx, console.UIPrincipal(ctx), req.ID, req.Confirm, req.IdempotencyKey)
	return response(result, err), nil
}

func (c *ControllerV1) Check(ctx context.Context, req *v1.CheckReq) (*v1.Response, error) {
	if _, ok := authorize(ctx); !ok {
		return nil, nil
	}
	if err := decode(ctx, req, 4096); err != nil {
		return response(nil, err), nil
	}
	result, err := console.New(g.DB()).CheckSuppression(ctx, console.UIPrincipal(ctx), req.Recipient)
	if result.Suppressed {
		return response(g.Map{"suppressed": true, "entry": result.Entry}, nil), nil
	}
	return response(g.Map{"suppressed": false}, err), nil
}

func (c *ControllerV1) ImportD1(ctx context.Context, req *v1.ImportReq) (*v1.Response, error) {
	_, ok := authorize(ctx)
	if !ok {
		return nil, nil
	}
	if err := decode(ctx, req, 8*1024*1024); err != nil {
		return response(nil, err), nil
	}
	result, err := console.New(g.DB()).ImportSuppressions(ctx, console.UIPrincipal(ctx), req.Entries, req.IdempotencyKey)
	return response(result, err), nil
}
