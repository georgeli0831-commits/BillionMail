package batch_mail

import (
	"billionmail-core/api/batch_mail/v1"
	"billionmail-core/internal/service/batch_mail"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	"billionmail-core/internal/service/okwhip/unsubscribe_contacts"
	"billionmail-core/internal/service/public"
	"context"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/errors/gerror"
	"github.com/gogf/gf/v2/frame/g"
)

func (c *ControllerV1) Unsubscribe(ctx context.Context, req *v1.UnsubscribeReq) (res *v1.UnsubscribeRes, err error) {
	res = &v1.UnsubscribeRes{}
	claims, err := batch_mail.VerifyExistingUnsubscribeJWT(ctx, req.Jwt)
	if err != nil || claims.Email == "" || len(req.GroupId) == 0 {
		markUnavailableUnsubscribe(ctx, err)
		res.SetError(gerror.New(public.LangCtx(ctx, "Invalid token or group information")))
		return res, nil
	}
	groups := make([]int64, 0, len(req.GroupId))
	for _, id := range req.GroupId {
		if id <= 0 {
			res.SetError(gerror.New("Invalid group information"))
			return res, nil
		}
		groups = append(groups, int64(id))
	}
	err = g.DB().Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		mutation := func(ctx context.Context, tx gdb.TX, ref unsubscribe.Reference) error {
			_, err := unsubscribe_contacts.ApplyGroupsChanged(ctx, tx, claims.Email, groups, int64(claims.TemplateId), int64(claims.TaskId), !unsubscribe.Enabled())
			return err
		}
		if unsubscribe.Enabled() {
			_, err := unsubscribe.ApplyLegacyTx(ctx, tx, unsubscribe.Reference{Recipient: claims.Email, TaskID: int64(claims.TaskId), APITemplateID: int64(claims.TemplateId), Provenance: "legacy"}, mutation)
			return err
		}
		return mutation(ctx, tx, unsubscribe.Reference{})
	})
	if err != nil {
		markUnavailableUnsubscribe(ctx, err)
		res.SetError(gerror.New(public.LangCtx(ctx, "Failed to process unsubscribe request; please retry or reply to the original email")))
		return res, nil
	}
	res.SetSuccess(public.LangCtx(ctx, "You have been successfully unsubscribed"))
	return res, nil
}
