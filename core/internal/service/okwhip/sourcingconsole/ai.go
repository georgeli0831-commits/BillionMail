package sourcingconsole

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingai"
	"billionmail-core/internal/service/okwhip/strictjson"
	"context"

	"github.com/gogf/gf/v2/database/gdb"
)

type AIStartArgs struct {
	Input          sourcingai.StartInput `json:"input"`
	IdempotencyKey string                `json:"idempotency_key"`
}
type AICancelArgs struct {
	RunID          string `json:"run_id"`
	Version        int    `json:"version"`
	IdempotencyKey string `json:"idempotency_key"`
}

func executeAI(ctx context.Context, db gdb.DB, p authz.Principal, action authz.Action, raw []byte, actor sourcing.Actor) (any, bool, error) {
	if !sourcingai.Enabled() {
		return nil, false, sourcingai.ErrDisabled
	}
	store := sourcingai.NewStore(db)
	if p.Channel == "mcp" {
		actor.Source = "mcp"
	}
	switch action {
	case authz.SourcingAIStart:
		var a AIStartArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, err := store.Start(ctx, a.Input, p, actor)
		return r, true, err
	case authz.SourcingAICancel:
		var a AICancelArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, err := store.Cancel(ctx, a.RunID, a.Version, p, actor)
		return r, true, err
	case authz.SourcingAIGet, authz.SourcingAIResult:
		var a SearchGetArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, false, err
		}
		if action == authz.SourcingAIGet {
			r, err := store.Get(ctx, a.RunID, p)
			return r, false, err
		}
		r, err := store.Result(ctx, a.RunID, p)
		return r, false, err
	case authz.SourcingAIMetadata:
		var a EmptyArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, false, err
		}
		r, err := store.Metadata(ctx)
		return r, false, err
	}
	return nil, false, authz.ErrActionDenied
}
