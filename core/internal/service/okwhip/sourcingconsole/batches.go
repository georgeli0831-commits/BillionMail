package sourcingconsole

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/customerbatch"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/strictjson"
	"context"
	"github.com/gogf/gf/v2/database/gdb"
)

type DefaultStrategyArgs struct {
	Confirm        bool   `json:"confirm"`
	IdempotencyKey string `json:"idempotency_key"`
}

func executeBatches(ctx context.Context, db gdb.DB, p authz.Principal, action authz.Action, raw []byte, actor sourcing.Actor) (any, bool, error) {
	switch action {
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
