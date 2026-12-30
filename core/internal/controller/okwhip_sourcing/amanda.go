package okwhip_sourcing

import (
	"context"

	v1 "billionmail-core/api/okwhip_sourcing/v1"
	"billionmail-core/internal/service/okwhip/outreach"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"github.com/gogf/gf/v2/database/gdb"
)

func (c *ControllerV1) MailAmandaInbox(ctx context.Context, _ *v1.MailAmandaInboxReq) (*v1.Response, error) {
	return healthAdmin(ctx, outreach.AmandaInbox)
}
func (c *ControllerV1) MailAmandaPreferences(ctx context.Context, _ *v1.MailAmandaPreferencesReq) (*v1.Response, error) {
	return healthAdmin(ctx, outreach.AmandaPreferences)
}
func (c *ControllerV1) MailAmandaAIDraft(ctx context.Context, _ *v1.MailAmandaAIDraftReq) (*v1.Response, error) {
	return healthAdmin(ctx, outreach.AmandaAIDraft)
}
func (c *ControllerV1) MailAmandaComposeDraft(ctx context.Context, _ *v1.MailAmandaComposeDraftReq) (*v1.Response, error) {
	return healthAdmin(ctx, outreach.AmandaComposeDraft)
}
func (c *ControllerV1) MailAmandaSendIndex(ctx context.Context, _ *v1.MailAmandaSendIndexReq) (*v1.Response, error) {
	return healthAdmin(ctx, outreach.AmandaSendIndex)
}
func (c *ControllerV1) MailAmandaGroups(ctx context.Context, _ *v1.MailAmandaGroupsReq) (*v1.Response, error) {
	return healthAdmin(ctx, outreach.AmandaGroups)
}
func (c *ControllerV1) MailAmandaThreads(ctx context.Context, _ *v1.MailAmandaThreadsReq) (*v1.Response, error) {
	return healthAdmin(ctx, outreach.AmandaConversations)
}
func (c *ControllerV1) MailAmandaReplyPreview(ctx context.Context, _ *v1.MailAmandaReplyPreviewReq) (*v1.Response, error) {
	return healthAdmin(ctx, outreach.PreviewAmandaReply)
}
func (c *ControllerV1) MailAmandaReplyDispatch(ctx context.Context, _ *v1.MailAmandaReplyDispatchReq) (*v1.Response, error) {
	return healthAdmin(ctx, outreach.DispatchAmandaReply)
}

func (c *ControllerV1) MailAmandaDomainCheck(ctx context.Context, _ *v1.MailAmandaDomainCheckReq) (*v1.Response, error) {
	return healthAdmin(ctx, outreach.AmandaDomainCheck)
}

func (c *ControllerV1) MailAmandaEngagement(ctx context.Context, _ *v1.MailAmandaEngagementReq) (*v1.Response, error) {
	return healthAdmin(ctx, outreach.AmandaEngagement)
}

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

func (c *ControllerV1) MailAmandaSchedule(ctx context.Context, _ *v1.MailAmandaScheduleReq) (*v1.Response, error) {
	return healthAdmin(ctx, outreach.AmandaSchedule)
}

// Keep fields explicit for strictjson. No sender, credentials, owner,
// alternate provider, HTML, footer, or delivery status comes from the browser.
type amandaConfirmRequest struct {
	ResumeOnly    bool                          `json:"resume_only,omitempty"`
	Channel       string                        `json:"channel,omitempty"`
	Variants      []string                      `json:"variants,omitempty"`
	Tracking      bool                          `json:"tracking,omitempty"`
	Design        *outreachsmtp.Design          `json:"design,omitempty"`
	Personalized  []outreach.AmandaPersonalized `json:"personalized,omitempty"`
	ReviewIDs     []int64                       `json:"review_ids,omitempty"`
	ReviewID      int64                         `json:"review_id"`
	Recipients    []string                      `json:"recipients"`
	Subject       string                        `json:"subject"`
	Body          string                        `json:"body"`
	BatchReviewed bool                          `json:"batch_reviewed"`
	Confirmed     bool                          `json:"confirmed"`
	Fingerprint   string                        `json:"fingerprint"`
	Index         *int                          `json:"index"`
}

func (c *ControllerV1) MailAmandaDispatch(ctx context.Context, _ *v1.MailAmandaDispatchReq) (*v1.Response, error) {
	return healthAdmin(ctx, func(ctx context.Context, db gdb.DB, actor int64, in amandaConfirmRequest) (outreach.AmandaReceipt, error) {
		return outreach.DispatchAmanda(ctx, db, actor, outreach.AmandaConfirm{
			AmandaDraft: outreach.AmandaDraft{ResumeOnly: in.ResumeOnly, Channel: in.Channel, Variants: in.Variants, Tracking: in.Tracking, Design: in.Design, Personalized: in.Personalized, ReviewID: in.ReviewID, Recipients: in.Recipients, Subject: in.Subject, Body: in.Body, BatchReviewed: in.BatchReviewed, ReviewIDs: in.ReviewIDs},
			Confirmed:   in.Confirmed, Fingerprint: in.Fingerprint, Index: in.Index,
		})
	})
}

func (c *ControllerV1) MailAmandaFollowup(ctx context.Context, _ *v1.MailAmandaFollowupReq) (*v1.Response, error) {
	return healthAdmin(ctx, outreach.AmandaFollowup)
}
