// Okwhip modification, 2026-12-01: AI customer data audit endpoints. Every
// call re-checks a live administrator; writes need a same-origin JSON POST.
package okwhip_customer_audit

import (
	v1 "billionmail-core/api/okwhip_customer_audit/v1"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/customeraudit"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"billionmail-core/internal/service/okwhip/sso"
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

type ControllerV1 struct{}

func NewV1() *ControllerV1 { return &ControllerV1{} }

var store = func() *customeraudit.Store { return customeraudit.NewStore(g.DB()) }

// liveAdmin is the request-time role check. The Store re-checks the same
// account inside every write transaction, so a revocation between this check
// and the commit still blocks the write.
var liveAdmin = func(ctx context.Context, accountID int64) bool {
	roles, err := authz.ActiveRoles(ctx, g.DB(), accountID)
	return err == nil && authz.HasRole(roles, "admin")
}

var errAdmin = errors.New("仅管理员可以使用客户数据审查")

type result interface{ SetError(error) }

// guard returns the live admin id, or sets an error on res. write=true also
// requires a same-origin JSON POST with the console header.
func guard(ctx context.Context, res result, write bool) (int64, bool) {
	r := g.RequestFromCtx(ctx)
	r.Response.Header().Set("Cache-Control", "no-store")
	r.Response.Header().Set("Referrer-Policy", "no-referrer")
	accountID := r.GetCtxVar("accountId").Int64()
	if accountID <= 0 {
		res.SetError(errAdmin)
		return 0, false
	}
	if !liveAdmin(ctx, accountID) || (write && !jsonPost(r)) {
		res.SetError(errAdmin)
		return 0, false
	}
	return accountID, true
}

func jsonPost(r *ghttp.Request) bool {
	public, err := sso.PublicURL()
	if err != nil {
		return false
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		return false
	}
	origin := r.Header.Get("Origin")
	media := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]))
	return r.Method == http.MethodPost && media == "application/json" && r.Header.Get("X-Okwhip-Login") == "1" && (origin == "" || origin == public)
}

// publicError keeps reviewer-facing rule errors and hides storage details.
func publicError(err error) error {
	for _, known := range []error{customeraudit.ErrInvalid, customeraudit.ErrNotFound, customeraudit.ErrBusy, customeraudit.ErrIdempotency,
		customeraudit.ErrStale, customeraudit.ErrPolicy, customeraudit.ErrModel, customeraudit.ErrRefused, customeraudit.ErrActor, customeraudit.ErrBudget} {
		if errors.Is(err, known) {
			var refused *customeraudit.RefusedError
			if errors.As(err, &refused) {
				return refused
			}
			return known
		}
	}
	g.Log().Warning(context.Background(), "customer audit: ", err)
	return errors.New("客户数据审查暂时不可用")
}

func (c *ControllerV1) Overview(ctx context.Context, req *v1.OverviewReq) (*v1.OverviewRes, error) {
	res := &v1.OverviewRes{}
	if _, ok := guard(ctx, res, false); !ok {
		return res, nil
	}
	data, err := store().Overview(ctx)
	if err != nil {
		res.SetError(publicError(err))
		return res, nil
	}
	res.Success, res.Data = true, data
	return res, nil
}

func (c *ControllerV1) RunCreate(ctx context.Context, req *v1.RunCreateReq) (*v1.RunRes, error) {
	res := &v1.RunRes{}
	actor, ok := guard(ctx, res, true)
	if !ok {
		return res, nil
	}
	run, err := store().CreateRun(ctx, actor, customeraudit.Scope{Kinds: req.Kinds, StrategyID: req.StrategyID, ImportBatchID: req.ImportBatchID,
		CompanyStatus: req.CompanyStatus, GroupID: req.GroupID, CreatedFrom: req.CreatedFrom, CreatedTo: req.CreatedTo,
		Recorded: &sourcingsearch.RecordedFilters{Countries: req.Countries, States: req.States, CompanyTypes: req.CompanyTypes, CompanyTypeLabels: req.CompanyTypeLabels,
			Industries: req.Industries, SizeBands: req.SizeBands, Products: req.Products, HSCodes: req.HSCodes}}, req.IdempotencyKey)
	if err != nil {
		res.SetError(publicError(err))
		return res, nil
	}
	res.Success, res.Data = true, run
	return res, nil
}

func (c *ControllerV1) RunStep(ctx context.Context, req *v1.RunStepReq) (*v1.RunRes, error) {
	res := &v1.RunRes{}
	actor, ok := guard(ctx, res, true)
	if !ok {
		return res, nil
	}
	run, err := store().Step(ctx, actor, req.RunID)
	if err != nil {
		res.SetError(publicError(err))
		return res, nil
	}
	res.Success, res.Data = true, run
	return res, nil
}

func (c *ControllerV1) RunCancel(ctx context.Context, req *v1.RunCancelReq) (*v1.RunRes, error) {
	res := &v1.RunRes{}
	actor, ok := guard(ctx, res, true)
	if !ok {
		return res, nil
	}
	run, err := store().Cancel(ctx, actor, req.RunID)
	if err != nil {
		res.SetError(publicError(err))
		return res, nil
	}
	res.Success, res.Data = true, run
	return res, nil
}

func (c *ControllerV1) RunGet(ctx context.Context, req *v1.RunGetReq) (*v1.RunRes, error) {
	res := &v1.RunRes{}
	if _, ok := guard(ctx, res, false); !ok {
		return res, nil
	}
	run, err := store().GetRun(ctx, req.RunID)
	if err != nil {
		res.SetError(publicError(err))
		return res, nil
	}
	res.Success, res.Data = true, run
	return res, nil
}

func (c *ControllerV1) Findings(ctx context.Context, req *v1.FindingsReq) (*v1.FindingsRes, error) {
	res := &v1.FindingsRes{}
	if _, ok := guard(ctx, res, false); !ok {
		return res, nil
	}
	list, total, err := store().Findings(ctx, customeraudit.FindingQuery{RunID: req.RunID, Class: req.Class, Status: req.Status, Kind: req.Kind, Page: req.Page, Size: req.Size})
	if err != nil {
		res.SetError(publicError(err))
		return res, nil
	}
	res.Success, res.Data.List, res.Data.Total = true, list, total
	return res, nil
}

func (c *ControllerV1) Decide(ctx context.Context, req *v1.DecideReq) (*v1.ActionRes, error) {
	res := &v1.ActionRes{}
	actor, ok := guard(ctx, res, true)
	if !ok {
		return res, nil
	}
	action, err := store().Decide(ctx, actor, customeraudit.Decision{FindingID: req.FindingID, FindingVersion: req.FindingVersion, Decision: req.Decision,
		CanonicalID: req.CanonicalID, ArchiveIDs: req.ArchiveIDs, IdempotencyKey: req.IdempotencyKey})
	if err != nil {
		res.SetError(publicError(err))
		return res, nil
	}
	res.Success, res.Data = true, action
	return res, nil
}

func (c *ControllerV1) Suggest(ctx context.Context, req *v1.SuggestReq) (*v1.SuggestRes, error) {
	res := &v1.SuggestRes{}
	actor, ok := guard(ctx, res, true)
	if !ok {
		return res, nil
	}
	out, err := store().Suggest(ctx, actor, customeraudit.AIRequest{RunID: req.RunID, Supplier: req.Supplier, Model: req.Model, Limit: req.Limit, FindingIDs: req.FindingIDs})
	if err != nil {
		res.SetError(publicError(err))
		return res, nil
	}
	res.Success, res.Data = true, out
	return res, nil
}

func (c *ControllerV1) AutoClean(ctx context.Context, req *v1.AutoCleanReq) (*v1.AutoCleanRes, error) {
	res := &v1.AutoCleanRes{}
	actor, ok := guard(ctx, res, true)
	if !ok {
		return res, nil
	}
	out, err := store().AutoClean(ctx, actor, req.RunID, req.Limit)
	if err != nil {
		res.SetError(publicError(err))
		return res, nil
	}
	res.Success, res.Data = true, out
	return res, nil
}

func (c *ControllerV1) Undo(ctx context.Context, req *v1.UndoReq) (*v1.ActionRes, error) {
	res := &v1.ActionRes{}
	actor, ok := guard(ctx, res, true)
	if !ok {
		return res, nil
	}
	out, err := store().Undo(ctx, actor, req.ActionID, req.IdempotencyKey)
	if err != nil {
		res.SetError(publicError(err))
		return res, nil
	}
	res.Success, res.Data = true, out
	return res, nil
}

func (c *ControllerV1) AIBudget(ctx context.Context, req *v1.AIBudgetReq) (*v1.AIBudgetRes, error) {
	res := &v1.AIBudgetRes{}
	actor, ok := guard(ctx, res, true)
	if !ok {
		return res, nil
	}
	out, err := store().SetAIBudget(ctx, actor, req.RunID, req.Calls, req.Tokens)
	if err != nil {
		res.SetError(publicError(err))
		return res, nil
	}
	res.Success, res.Data = true, out
	return res, nil
}
