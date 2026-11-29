package sourcingconsole

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"billionmail-core/internal/service/okwhip/strictjson"
	"context"
	"github.com/gogf/gf/v2/database/gdb"
)

type SearchStartArgs struct {
	StrategyID      int64            `json:"strategy_id"`
	StrategyVersion int              `json:"strategy_version"`
	Filters         sourcing.Filters `json:"filters"`
	Limit           int              `json:"limit"`
	IdempotencyKey  string           `json:"idempotency_key"`
}
type SearchGetArgs struct {
	RunID string `json:"run_id"`
}
type SearchResultsArgs struct {
	RunID  string `json:"run_id"`
	Cursor string `json:"cursor"`
	Limit  int    `json:"limit"`
}
type EmptyArgs struct{}
type SearchDiscoverArgs struct {
	Input          sourcingsearch.DiscoveryInput `json:"input"`
	IdempotencyKey string                        `json:"idempotency_key"`
}

func executeSearch(ctx context.Context, db gdb.DB, principal authz.Principal, action authz.Action, raw []byte, actor sourcing.Actor) (any, bool, error) {
	if !sourcingsearch.Enabled() {
		return nil, false, sourcingsearch.ErrDisabled
	}
	store := sourcingsearch.NewStore(db)
	switch action {
	case authz.SourcingSearchDiscover:
		var a SearchDiscoverArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, e := store.Discover(ctx, a.Input, principal, actor)
		return r, true, e
	case authz.SourcingSearchDiscoveryGet:
		var a SearchGetArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, false, err
		}
		r, e := store.GetDiscovery(ctx, a.RunID, principal)
		return r, false, e
	case authz.SourcingSearchStart:
		var a SearchStartArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, e := store.Start(ctx, sourcingsearch.StartInput{StrategyID: a.StrategyID, StrategyVersion: a.StrategyVersion, Filters: a.Filters, Limit: a.Limit}, actor)
		return r, true, e
	case authz.SourcingSearchGet:
		var a SearchGetArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, false, err
		}
		r, e := store.GetRun(ctx, a.RunID)
		return r, false, e
	case authz.SourcingSearchResults:
		var a SearchResultsArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, false, err
		}
		r, e := store.Results(ctx, a.RunID, a.Cursor, a.Limit)
		return r, false, e
	case authz.SourcingSearchProviderStatus:
		var a EmptyArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, false, err
		}
		status := sourcingsearch.NewBraveClient(sourcingsearch.BraveConfigFromEnv(), nil).Status()
		state := status.State
		if state == "configured" {
			state = "ready"
		}
		return map[string]any{"provider": status.Provider, "enabled": status.Enabled, "configured": status.Configured, "storage_rights_confirmed": status.StorageRightsConfirmed, "status": state}, false, nil
	}
	return nil, false, authz.ErrActionDenied
}
