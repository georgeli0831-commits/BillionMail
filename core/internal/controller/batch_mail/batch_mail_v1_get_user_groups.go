package batch_mail

import (
	"billionmail-core/internal/service/batch_mail"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	"billionmail-core/internal/service/public"
	"context"
	"github.com/gogf/gf/v2/errors/gerror"
	"github.com/gogf/gf/v2/frame/g"

	"billionmail-core/api/batch_mail/v1"
)

func (c *ControllerV1) GetUserGroups(ctx context.Context, req *v1.GetUserGroupsReq) (res *v1.GetUserGroupsRes, err error) {
	res = &v1.GetUserGroupsRes{}
	if unsubscribe.Enabled() {
		if r := g.RequestFromCtx(ctx); r != nil {
			r.Response.Header().Set("X-Unsubscribe-Scope", "all-marketing")
		}
	}

	claims, verifyErr := batch_mail.VerifyExistingUnsubscribeJWT(ctx, req.Jwt)
	if verifyErr != nil || claims.Email == "" {
		res.SetError(gerror.New("Invalid token"))
		return res, nil
	}

	var groups []*v1.GroupInfo
	err = g.DB().Model("bm_contacts c").
		LeftJoin("bm_contact_groups cg", "c.group_id = cg.id").
		Fields("cg.id, cg.name").
		Where("c.email", claims.Email).
		Where("c.active", 1).
		Scan(&groups)
	if err != nil {
		res.SetError(gerror.New("Failed to get user groups"))
		return
	}

	res.Data = groups
	res.SetSuccess(public.LangCtx(ctx, "Success"))
	return
}
