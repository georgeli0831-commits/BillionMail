package okwhip_sourcing

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	v1 "billionmail-core/api/okwhip_sourcing/v1"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/mailhealth"
	"billionmail-core/internal/service/okwhip/outreach"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sso"
	"billionmail-core/internal/service/okwhip/strictjson"
	"billionmail-core/internal/service/rbac"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

func (c *ControllerV1) MailHealthStatus(ctx context.Context, _ *v1.MailHealthStatusReq) (*v1.Response, error) {
	return healthAdmin(ctx, mailhealth.Inspect)
}

func (c *ControllerV1) MailHealthMailbox(ctx context.Context, _ *v1.MailHealthMailboxReq) (*v1.Response, error) {
	return healthAdmin(ctx, saveMailbox)
}

func (c *ControllerV1) MailHealthCheck(ctx context.Context, _ *v1.MailHealthCheckReq) (*v1.Response, error) {
	return healthAdmin(ctx, mailhealth.CheckMailbox)
}

func (c *ControllerV1) MailHealthSync(ctx context.Context, _ *v1.MailHealthSyncReq) (*v1.Response, error) {
	return healthAdmin(ctx, mailhealth.SyncReplies)
}

func (c *ControllerV1) MailHealthEvent(ctx context.Context, _ *v1.MailHealthEventReq) (*v1.Response, error) {
	return healthAdmin(ctx, func(ctx context.Context, db gdb.DB, actor int64, in mailhealth.Event) (bool, error) {
		if in.Kind == "verified_sent" || in.Kind == "verified_unsent" {
			return outreach.Reconcile(ctx, db, actor, in)
		}
		return mailhealth.Record(ctx, db, actor, in)
	})
}

func (c *ControllerV1) MailHealthResume(ctx context.Context, _ *v1.MailHealthResumeReq) (*v1.Response, error) {
	return healthAdmin(ctx, mailhealth.Resume)
}

func (c *ControllerV1) MailOutreachPreview(ctx context.Context, _ *v1.MailOutreachPreviewReq) (*v1.Response, error) {
	return healthAdmin(ctx, outreach.Preview)
}

func (c *ControllerV1) MailOutreachDispatch(ctx context.Context, _ *v1.MailOutreachDispatchReq) (*v1.Response, error) {
	return healthAdmin(ctx, outreach.Dispatch)
}

type mailboxRequest struct {
	Provider      string `json:"provider"`
	Email         string `json:"email"`
	Name          string `json:"name"`
	Limits        []int  `json:"limits"`
	Active        bool   `json:"active"`
	Password      string `json:"password"`
	AdminPassword string `json:"admin_password"`
}

var errReauth = errors.New("请核对当前后台登录密码，或稍后再试")

func saveMailbox(ctx context.Context, db gdb.DB, actor int64, in mailboxRequest) (bool, error) {
	if in.AdminPassword == "" || len(in.AdminPassword) > 512 || sso.Reauthenticate(ctx, actor, func() error {
		return rbac.VerifyAccountPassword(ctx, actor, in.AdminPassword)
	}) != nil {
		return false, errReauth
	}
	return mailhealth.Save(ctx, db, actor, mailhealth.Mailbox{Provider: in.Provider, Email: in.Email, Name: in.Name, Active: in.Active, Limits: in.Limits, Password: in.Password})
}

func decodeHealth[I any](body []byte, input *I) error {
	limit := 48 << 10
	switch any(input).(type) {
	case *outreach.AmandaBatchDraftInput, *outreach.AmandaComposeDraftInput:
		if len(body) > 1<<20 {
			return strictjson.ErrInvalid
		}
		return strictjson.DecodeNested(body, input)
	case *outreach.AmandaScheduleRequest:
		// Apply the preview limits to the complete confirmation envelope.
		// Only the nested personalized copies can use the extra space.
		if len(body) > 1<<20 || strictjson.DecodeNested(body, input) != nil {
			return strictjson.ErrInvalid
		}
		if len(body) > 384<<10 {
			var envelope struct {
				Draft struct {
					Personalized json.RawMessage `json:"personalized"`
				} `json:"draft"`
			}
			if json.Unmarshal(body, &envelope) != nil || len(envelope.Draft.Personalized) < 3 || len(body)-len(envelope.Draft.Personalized) > 384<<10 {
				return strictjson.ErrInvalid
			}
		}
		return nil
	case *outreach.AmandaDraft, *amandaConfirmRequest:
		if len(body) > 1<<20 || strictjson.DecodeNested(body, input) != nil {
			return strictjson.ErrInvalid
		}
		if len(body) > 384<<10 {
			var rest map[string]json.RawMessage
			if json.Unmarshal(body, &rest) != nil || len(rest["personalized"]) < 3 || len(body)-len(rest["personalized"]) > 384<<10 {
				return strictjson.ErrInvalid
			}
		}
		return nil
	case *outreach.AmandaGroupInput:
		if len(body) > 1<<20 || strictjson.DecodeNested(body, input) != nil {
			return strictjson.ErrInvalid
		}
		if len(body) > 384<<10 {
			var parts map[string]json.RawMessage
			if json.Unmarshal(body, &parts) != nil || len(body)-len(parts["profiles"]) > 384<<10 {
				return strictjson.ErrInvalid
			}
		}
		return nil
	case *outreach.AmandaDomainCheckInput:
		if len(body) > 16<<10 {
			return strictjson.ErrInvalid
		}
		return strictjson.DecodeNested(body, input)
	case *outreach.AmandaPreferenceInput:
		limit = 384 << 10
	}
	if len(body) > limit || strictjson.Decode(body, input) != nil {
		return strictjson.ErrInvalid
	}
	if message, ok := any(input).(*outreach.Input); ok {
		var fields map[string]json.RawMessage
		if json.Unmarshal(body, &fields) != nil || strictjson.Decode(fields["candidate"], &message.Candidate) != nil {
			return strictjson.ErrInvalid
		}
	}
	return nil
}

func healthAdmin[I, O any](ctx context.Context, operation func(context.Context, gdb.DB, int64, I) (O, error)) (*v1.Response, error) {
	res := &v1.Response{}
	fail := func(code int, msg string) (*v1.Response, error) {
		res.Code = code
		res.SetError(errors.New(msg))
		return res, nil
	}
	req := g.RequestFromCtx(ctx)
	if req == nil {
		return fail(403, "仅允许后台登录会话")
	}
	req.Response.Header().Set("Cache-Control", "no-store")
	req.Response.Header().Set("Referrer-Policy", "no-referrer")
	if !sourcing.Enabled() || sourcing.ValidateConfig() != nil || !abSameOriginJSON(req) || req.URL.RawQuery != "" {
		return fail(403, "仅允许当前后台会话")
	}
	actor := req.GetCtxVar("accountId").Int64()
	token, err := rbac.JWT().ParseTokenByRequest(req)
	if err != nil || token == nil || token.ApiToken || token.Subject != "access_token" || token.AccountId != actor || actor <= 0 {
		return fail(403, "请重新登录后台")
	}
	ctx, cancel := context.WithTimeout(ctx, 55*time.Second)
	defer cancel()
	db := g.DB()
	roles, err := authz.ActiveRoles(ctx, db, actor)
	if err != nil || !authz.HasRole(roles, "admin") {
		return fail(403, "仅管理员可管理发件通道")
	}
	var input I
	if decodeHealth(req.GetBody(), &input) != nil {
		return fail(1003, "请求字段无效")
	}
	result, err := operation(ctx, db, actor, input)
	if err != nil {
		switch any(input).(type) {
		case outreach.AmandaDomainCheckInput, outreach.AmandaScheduleRequest, outreach.AmandaBatchDraftInput, outreach.AmandaFollowupInput, outreach.AmandaAIDraftInput, outreach.AmandaInboxInput, outreach.AmandaPreferenceInput, outreach.AmandaComposeDraftInput, outreach.AmandaSendIndexInput, outreach.AmandaGroupInput, outreach.AmandaThreadsInput, outreach.AmandaReplyInput, outreach.AmandaReplyConfirm, outreach.AmandaLookup, outreach.AmandaDraft, amandaConfirmRequest, outreach.AmandaSelfTest, outreach.AmandaLimitChange:
			return fail(1006, outreach.PublicError(err))
		}
		if receipt, ok := any(result).(outreach.Receipt); ok {
			if receipt.Reference != "" {
				res.Data = receipt
			}
			return fail(1006, outreach.PublicError(err))
		}
		if errors.Is(err, mailhealth.ErrConnection) {
			return fail(1005, mailhealth.ErrConnection.Error())
		}
		if errors.Is(err, errReauth) {
			return fail(1003, errReauth.Error())
		}
		if errors.Is(err, mailhealth.ErrInvalid) {
			return fail(1003, "请核对发件配置、回执或最新暂停原因")
		}
		return fail(1005, "暂时无法核对邮件状态，请刷新后再检查")
	}
	res.Data = result
	res.SetSuccess("操作成功")
	return res, nil
}
