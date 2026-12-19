package sourcingconsole

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/strictjson"
	"context"
	"fmt"

	"github.com/gogf/gf/v2/database/gdb"
)

type AfterTx func(context.Context, gdb.TX, any) error

// Execute is shared by the UI HTTP adapter and Go MCP. The action and principal
// come from trusted adapters, never fields in the caller's JSON.
func Execute(ctx context.Context, db gdb.DB, principal authz.Principal, action authz.Action, raw []byte, after AfterTx) (any, bool, error) {
	if !sourcing.Enabled() || !authz.Enabled() {
		return nil, false, sourcing.ErrDisabled
	}
	if err := authz.Authorize(ctx, db, principal, action); err != nil {
		return nil, false, err
	}
	if principal.Channel == "mcp" && !ReadOnly(action) && after == nil {
		return nil, false, authz.ErrActionDenied
	}
	maxBody := 128 * 1024
	if action == authz.SourcingImportPreview || action == authz.SourcingImportCommit {
		maxBody = 4 * 1024 * 1024
	}
	if len(raw) == 0 || len(raw) > maxBody {
		return nil, false, &sourcing.ValidationError{Message: "请求超过大小限制"}
	}
	actor := sourcing.Actor{ID: principal.AccountID, Label: fmt.Sprintf("ui:%d", principal.AccountID), Source: "ui", Owner: principal.Channel == "ui", AfterTx: after}
	if principal.Channel == "mcp" {
		actor.Label = fmt.Sprintf("mcp:%s:%d", principal.ClientID, principal.TokenID)
		actor.Source = "mcp_rows"
	} else if action == authz.SourcingImportPreview || action == authz.SourcingImportCommit {
		actor.Source = "browser_file"
	}
	if action == authz.SourcingBatchesList || action == authz.SourcingBatchCompanies || action == authz.SourcingCustomsDefault || authz.IsSourcingMailAction(action) {
		return executeBatches(ctx, db, principal, action, raw, actor)
	}
	store := sourcing.NewStore(db)
	if authz.IsTaxonomyAction(action) {
		return executeTaxonomy(ctx, store, action, raw, actor)
	}
	if authz.IsAIAction(action) {
		return executeAI(ctx, db, principal, action, raw, actor)
	}
	if authz.IsSearchAction(action) {
		return executeSearch(ctx, db, principal, action, raw, actor)
	}
	switch action {
	case authz.SourcingStrategiesList:
		var a ListArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, false, err
		}
		r, e := store.ListStrategies(ctx, a.Limit, a.Offset)
		return r, false, e
	case authz.SourcingStrategiesGet:
		var a GetArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, false, err
		}
		r, e := store.GetStrategy(ctx, a.ID, a.Version)
		return r, false, e
	case authz.SourcingStrategiesCreate:
		var a StrategyCreateArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, e := store.CreateStrategy(ctx, a.Name, a.Config, actor)
		return r, true, e
	case authz.SourcingStrategiesUpdate:
		var a StrategyUpdateArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, e := store.UpdateStrategy(ctx, a.ID, a.Version, a.Name, a.Config, a.Status, actor)
		return r, true, e
	case authz.SourcingCompaniesList:
		var a CompanyListArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, false, err
		}
		r, e := store.ListCompanies(ctx, a.StrategyID, a.Status, a.Query, a.Limit, a.Offset)
		return r, false, e
	case authz.SourcingCompaniesGet:
		var a IDArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, false, err
		}
		r, e := store.GetCompany(ctx, a.ID)
		return r, false, e
	case authz.SourcingCompaniesCreate:
		var a CompanyCreateArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, e := store.CreateCompany(ctx, a.StrategyID, a.StrategyVersion, a.Company, actor)
		return r, true, e
	case authz.SourcingCompaniesUpdate:
		var a CompanyUpdateArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, e := store.UpdateCompany(ctx, a.ID, a.Version, a.Company, actor)
		return r, true, e
	case authz.SourcingCompaniesExclude:
		var a ExcludeArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, e := store.ExcludeCompany(ctx, a.ID, a.Version, a.Reason, actor)
		return r, true, e
	case authz.SourcingEvidenceAdd:
		var a EvidenceArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, e := store.AddEvidence(ctx, a.CompanyID, a.Version, a.Evidence, actor)
		return r, true, e
	case authz.SourcingContactsAdd:
		var a ContactArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, e := store.AddContact(ctx, a.CompanyID, a.Version, a.Contact, actor)
		return r, true, e
	case authz.SourcingImportPreview:
		var a ImportPreviewArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, false, err
		}
		r, e := store.PreviewImport(ctx, a.Import, actor)
		return r, false, e
	case authz.SourcingImportCommit:
		var a ImportArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, false, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, e := store.CommitImport(ctx, a.Import, actor)
		return r, true, e
	case authz.SourcingCompaniesApprove:
		if principal.Channel != "ui" {
			return nil, false, authz.ErrActionDenied
		}
		var a ApproveArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, e := store.Approve(ctx, a.ID, a.Version, a.ContactID, a.Confirm, actor)
		return r, true, e
	}
	return nil, false, authz.ErrActionDenied
}

func ReadOnly(action authz.Action) bool {
	if authz.IsAIAction(action) {
		return action != authz.SourcingAIStart && action != authz.SourcingAICancel
	}
	if authz.IsSearchAction(action) {
		return action != authz.SourcingSearchStart && action != authz.SourcingSearchDiscover
	}
	if authz.IsSourcingMailAction(action) {
		switch action {
		case authz.SourcingBatchMailReviewSubmit, authz.SourcingBatchMailManualSubmit, authz.SourcingBatchMailConsentRecord,
			authz.SourcingBatchMailConsentRevoke, authz.SourcingBatchMailCampaignQueue:
			return false
		default:
			return true
		}
	}
	return action == authz.SourcingLabelsList || action == authz.SourcingBatchCompanies || action == authz.SourcingBatchesList || action == authz.SourcingStrategiesList || action == authz.SourcingStrategiesGet || action == authz.SourcingCompaniesList || action == authz.SourcingCompaniesGet || action == authz.SourcingImportPreview
}
