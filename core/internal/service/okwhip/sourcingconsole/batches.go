package sourcingconsole

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/customerbatch"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/strictjson"
	"context"
	"errors"

	"github.com/gogf/gf/v2/database/gdb"
)

type DefaultStrategyArgs struct {
	Confirm        bool   `json:"confirm"`
	IdempotencyKey string `json:"idempotency_key"`
}

func executeBatches(ctx context.Context, db gdb.DB, p authz.Principal, action authz.Action, raw []byte, actor sourcing.Actor) (any, bool, error) {
	if authz.IsSourcingMailAction(action) && p.Channel != "ui" {
		return nil, false, authz.ErrActionDenied
	}
	switch action {
	case authz.SourcingBatchMailPreview:
		var in bulkmail.PreviewInput
		if err := strictjson.Decode(raw, &in); err != nil {
			return nil, false, err
		}
		result, err := bulkmail.Preview(ctx, db, in)
		if errors.Is(err, customerbatch.ErrInvalid) {
			return nil, false, &sourcing.ValidationError{Message: "所选公司不属于可预检的批次"}
		}
		return result, false, err
	case authz.SourcingBatchMailManualPreview:
		var in struct {
			Addresses string `json:"addresses"`
		}
		if err := strictjson.Decode(raw, &in); err != nil {
			return nil, false, err
		}
		result, err := bulkmail.PreviewManual(ctx, db, in.Addresses)
		return result, false, err
	case authz.SourcingBatchMailManualSubmit:
		var in bulkmail.ManualReviewInput
		if err := strictjson.Decode(raw, &in); err != nil {
			return nil, true, err
		}
		result, err := bulkmail.SubmitManualReview(ctx, db, actor.ID, in)
		return result, true, validateMailReviewError(err)
	case authz.SourcingBatchMailReviewSubmit:
		var in bulkmail.ReviewInput
		if err := strictjson.Decode(raw, &in); err != nil {
			return nil, true, err
		}
		result, err := bulkmail.SubmitReview(ctx, db, actor.ID, in)
		return result, true, validateMailReviewError(err)
	case authz.SourcingBatchMailReviewList:
		var in struct {
			BatchID  int64 `json:"batch_id"`
			MyManual bool  `json:"my_manual"`
		}
		if err := strictjson.Decode(raw, &in); err != nil {
			return nil, false, err
		}
		if in.MyManual {
			if in.BatchID != 0 {
				return nil, false, validateMailReviewError(customerbatch.ErrInvalid)
			}
			result, err := bulkmail.ListDirectReviews(ctx, db, actor.ID)
			return result, false, validateMailReviewError(err)
		}
		result, err := bulkmail.ListReviews(ctx, db, in.BatchID)
		return result, false, validateMailReviewError(err)
	case authz.SourcingBatchMailConsentGet:
		var in struct {
			Email string `json:"email"`
		}
		if err := strictjson.Decode(raw, &in); err != nil {
			return nil, false, err
		}
		result, err := bulkmail.GetConsent(ctx, db, in.Email)
		return result, false, err
	case authz.SourcingBatchMailConsentRecord:
		var in bulkmail.ConsentInput
		if err := strictjson.Decode(raw, &in); err != nil {
			return nil, true, err
		}
		result, err := bulkmail.RecordConsent(ctx, db, actor.ID, in)
		return result, true, err
	case authz.SourcingBatchMailConsentRevoke:
		var in bulkmail.ConsentRevokeInput
		if err := strictjson.Decode(raw, &in); err != nil {
			return nil, true, err
		}
		result, err := bulkmail.RevokeConsent(ctx, db, actor.ID, in)
		return result, true, err
	case authz.SourcingBatchMailCampaignPreview:
		var in bulkmail.CampaignInput
		if err := strictjson.Decode(raw, &in); err != nil {
			return nil, false, err
		}
		result, err := bulkmail.CampaignDetails(ctx, db, actor.ID, in)
		return result, false, err
	case authz.SourcingBatchMailCampaignQueue:
		var in bulkmail.CampaignConfirm
		if err := strictjson.Decode(raw, &in); err != nil {
			return nil, true, err
		}
		result, err := bulkmail.QueueCampaign(ctx, db, actor.ID, in)
		return result, true, err
	case authz.SourcingBatchMailReviewGet:
		var in IDArgs
		if err := strictjson.Decode(raw, &in); err != nil {
			return nil, false, err
		}
		result, err := bulkmail.GetReview(ctx, db, actor.ID, in.ID)
		return result, false, validateMailReviewError(err)
	case authz.SourcingBatchCompanies:
		var in customerbatch.CompaniesInput
		if err := strictjson.DecodeNested(raw, &in); err != nil {
			return nil, false, err
		}
		r, err := customerbatch.Companies(ctx, db, in)
		return r, false, err
	case authz.SourcingBatchesList:
		var in customerbatch.ListInput
		if err := strictjson.DecodeNested(raw, &in); err != nil {
			return nil, false, err
		}
		r, err := customerbatch.List(ctx, db, in)
		return r, false, err
	case authz.SourcingCustomsDefault:
		if p.Channel != "ui" {
			return nil, false, authz.ErrActionDenied
		}
		var in DefaultStrategyArgs
		if err := strictjson.DecodeNested(raw, &in); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = in.IdempotencyKey
		r, err := sourcing.NewStore(db).EnsureCustomsStrategy(ctx, in.Confirm, actor)
		return r, true, err
	}
	return nil, false, authz.ErrActionDenied
}

func validateMailReviewError(err error) error {
	if errors.Is(err, customerbatch.ErrInvalid) {
		return &sourcing.ValidationError{Message: "群发审核参数无效，或所选公司不属于该批次"}
	}
	return err
}
