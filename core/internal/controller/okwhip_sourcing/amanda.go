package okwhip_sourcing

import (
	"context"

	v1 "billionmail-core/api/okwhip_sourcing/v1"
	"billionmail-core/internal/service/okwhip/outreach"
	"github.com/gogf/gf/v2/database/gdb"
)

func (c *ControllerV1) MailAmandaSelfTest(ctx context.Context, _ *v1.MailAmandaSelfTestReq) (*v1.Response, error) {
	return healthAdmin(ctx, outreach.DispatchAmandaSelfTest)
}
func (c *ControllerV1) MailAmandaLimit(ctx context.Context, _ *v1.MailAmandaLimitReq) (*v1.Response, error) {
	return healthAdmin(ctx, outreach.SetAmandaLimit)
}
func (c *ControllerV1) MailAmandaStatus(ctx context.Context, _ *v1.MailAmandaStatusReq) (*v1.Response, error) {
	return healthAdmin(ctx, outreach.AmandaStatusFor)
}
func (c *ControllerV1) MailAmandaPreview(ctx context.Context, _ *v1.MailAmandaPreviewReq) (*v1.Response, error) {
	return healthAdmin(ctx, outreach.PreviewAmanda)
}

// Keep fields explicit for strictjson. No sender, credentials, owner,
// alternate provider, HTML, footer, or delivery status comes from the browser.
type amandaConfirmRequest struct {
	ReviewID    int64    `json:"review_id"`
	Recipients  []string `json:"recipients"`
	Subject     string   `json:"subject"`
	Body        string   `json:"body"`
	Requested   bool     `json:"requested"`
	Confirmed   bool     `json:"confirmed"`
	Fingerprint string   `json:"fingerprint"`
	Index       *int     `json:"index"`
}

func (c *ControllerV1) MailAmandaDispatch(ctx context.Context, _ *v1.MailAmandaDispatchReq) (*v1.Response, error) {
	return healthAdmin(ctx, func(ctx context.Context, db gdb.DB, actor int64, in amandaConfirmRequest) (outreach.AmandaReceipt, error) {
		return outreach.DispatchAmanda(ctx, db, actor, outreach.AmandaConfirm{
			AmandaDraft: outreach.AmandaDraft{ReviewID: in.ReviewID, Recipients: in.Recipients, Subject: in.Subject, Body: in.Body, Requested: in.Requested},
			Confirmed:   in.Confirmed, Fingerprint: in.Fingerprint, Index: in.Index,
		})
	})
}
