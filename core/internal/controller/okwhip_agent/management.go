package okwhip_agent

import (
	v1 "billionmail-core/api/okwhip_agent/v1"
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/agenthttp"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/strictjson"
	"context"
	"errors"
	"net/http"

	"github.com/gogf/gf/v2/frame/g"
)

type ControllerV1 struct{}

func NewV1() *ControllerV1 { return &ControllerV1{} }

func owner(ctx context.Context, action authz.Action) (authz.Principal, bool) {
	r := g.RequestFromCtx(ctx)
	p := authz.Principal{Channel: "ui"}
	if r == nil {
		return p, false
	}
	r.Response.Header().Set("Cache-Control", "no-store")
	r.Response.Header().Set("Referrer-Policy", "no-referrer")
	if !agent.Enabled() || agent.ValidateConfig() != nil {
		r.Response.WriteStatus(http.StatusNotFound)
		return p, false
	}
	p.AccountID = r.GetCtxVar("accountId").Int64()
	if authz.Authorize(ctx, g.DB(), p, action) != nil {
		r.Response.WriteStatus(http.StatusForbidden)
		return p, false
	}
	return p, true
}

func decode(ctx context.Context, target interface{}) error {
	raw := g.RequestFromCtx(ctx).GetBody()
	if len(raw) == 0 || len(raw) > 4096 {
		return agent.ErrInvalid
	}
	if strictjson.Decode(raw, target) != nil {
		return agent.ErrInvalid
	}
	return nil
}

func response(data interface{}, err error) *v1.Response {
	res := &v1.Response{}
	if err != nil {
		res.Code = 1005
		if agent.HTTPStatus(err) == http.StatusBadRequest || agent.HTTPStatus(err) == http.StatusConflict {
			res.Code = 1003
		}
		res.SetError(errors.New("MCP 操作未完成，请检查权限、输入和服务状态后重试"))
		return res
	}
	res.Data = data
	res.SetSuccess("操作成功")
	return res
}

func (c *ControllerV1) List(ctx context.Context, req *v1.ListReq) (*v1.Response, error) {
	p, ok := owner(ctx, authz.AgentTokenList)
	if !ok {
		return nil, nil
	}
	clients, err := agent.NewStore(g.DB()).List(ctx, p)
	if err != nil {
		return response(nil, err), nil
	}
	// Production keeps the legacy three keys and adds exactly one profile key.
	if agent.ProductionRemote() {
		profile, scopes := agent.RemoteManagementProfile()
		return response(g.Map{"clients": clients, "agent_address": "unix:" + agenthttp.SocketDir + "/agent.sock", "available_scopes": scopes, "profile": profile}, nil), nil
	}
	address, err := agenthttp.AddressFromEnv()
	if err != nil {
		return response(nil, err), nil
	}
	return response(g.Map{"clients": clients, "agent_address": address, "available_scopes": authz.AvailableAgentActions()}, nil), nil
}

func (c *ControllerV1) Issue(ctx context.Context, req *v1.IssueReq) (*v1.Response, error) {
	p, ok := owner(ctx, authz.AgentTokenIssue)
	if !ok {
		return nil, nil
	}
	var input agent.IssueInput
	if err := decode(ctx, &input); err != nil {
		return response(nil, err), nil
	}
	result, err := agent.NewStore(g.DB()).Issue(ctx, p, input)
	return response(result, err), nil
}

func (c *ControllerV1) Revoke(ctx context.Context, req *v1.RevokeReq) (*v1.Response, error) {
	p, ok := owner(ctx, authz.AgentTokenRevoke)
	if !ok {
		return nil, nil
	}
	var input agent.RevokeInput
	if err := decode(ctx, &input); err != nil {
		return response(nil, err), nil
	}
	result, err := agent.NewStore(g.DB()).Revoke(ctx, p, input)
	return response(result, err), nil
}
