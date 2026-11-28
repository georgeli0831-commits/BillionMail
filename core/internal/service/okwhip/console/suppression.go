package console

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"errors"

	"github.com/gogf/gf/v2/database/gdb"
)

type SuppressionCheckResult struct {
	Entry      *suppression.Entry `json:"entry,omitempty"`
	Suppressed bool               `json:"suppressed"`
}

func (s *Service) CheckSuppression(ctx context.Context, principal authz.Principal, recipient string) (SuppressionCheckResult, error) {
	if err := s.authorize(ctx, principal, authz.SuppressionCheck); err != nil {
		return SuppressionCheckResult{}, err
	}
	if !suppression.Enabled() {
		return SuppressionCheckResult{}, suppression.ErrDisabled
	}
	if _, err := suppression.Normalize("email", recipient); err != nil {
		return SuppressionCheckResult{}, err
	}
	err := suppression.Check(ctx, s.DB, recipient)
	var refusal *suppression.ErrSuppressed
	if errors.As(err, &refusal) {
		return SuppressionCheckResult{Entry: &refusal.Entry, Suppressed: true}, nil
	}
	return SuppressionCheckResult{}, err
}

func (s *Service) AddSuppression(ctx context.Context, principal authz.Principal, input suppression.Input, idempotencyKey string, afterTx func(context.Context, gdb.TX, suppression.Result) error) (suppression.Entry, error) {
	if err := s.authorize(ctx, principal, authz.SuppressionAdd); err != nil {
		return suppression.Entry{}, err
	}
	actor := suppression.Actor{ID: principal.AccountID, IdempotencyKey: idempotencyKey, AfterTx: afterTx}
	if principal.Channel == "mcp" {
		if afterTx == nil {
			return suppression.Entry{}, errors.New("agent completion audit is required")
		}
		actor.Label = "agent:" + principal.ClientID
		input.Source = actor.Label
	}
	return suppression.NewStore(s.DB).Add(ctx, input, actor)
}

func (s *Service) ListSuppressions(ctx context.Context, principal authz.Principal, query string, limit, offset int) (suppression.Page, error) {
	if err := s.authorize(ctx, principal, authz.SuppressionList); err != nil {
		return suppression.Page{}, err
	}
	return suppression.NewStore(s.DB).List(ctx, query, limit, offset)
}

func (s *Service) RemoveSuppression(ctx context.Context, principal authz.Principal, id int64, confirm bool, idempotencyKey string) (suppression.Result, error) {
	if err := s.authorize(ctx, principal, authz.SuppressionRemove); err != nil {
		return suppression.Result{}, err
	}
	return suppression.NewStore(s.DB).Remove(ctx, id, confirm, suppression.Actor{ID: principal.AccountID, IdempotencyKey: idempotencyKey})
}

func (s *Service) ImportSuppressions(ctx context.Context, principal authz.Principal, entries []suppression.D1Entry, idempotencyKey string) (suppression.Result, error) {
	if err := s.authorize(ctx, principal, authz.SuppressionImport); err != nil {
		return suppression.Result{}, err
	}
	return suppression.NewStore(s.DB).ImportD1(ctx, entries, suppression.Actor{ID: principal.AccountID, IdempotencyKey: idempotencyKey})
}
