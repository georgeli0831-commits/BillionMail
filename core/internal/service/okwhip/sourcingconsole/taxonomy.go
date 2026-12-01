package sourcingconsole

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/strictjson"
	"context"
)

type LabelsListArgs struct {
	Kind   string `json:"kind"`
	Query  string `json:"query"`
	Limit  int    `json:"limit"`
	Offset int    `json:"offset"`
}
type LabelsSaveArgs struct {
	Kind           string `json:"kind"`
	Label          string `json:"label"`
	IdempotencyKey string `json:"idempotency_key"`
}
type LabelsArchiveArgs struct {
	ID             int64  `json:"id"`
	Version        int    `json:"version"`
	IdempotencyKey string `json:"idempotency_key"`
}

func executeTaxonomy(ctx context.Context, store *sourcing.Store, action authz.Action, raw []byte, actor sourcing.Actor) (any, bool, error) {
	switch action {
	case authz.SourcingLabelsList:
		var a LabelsListArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, false, err
		}
		result, err := store.ListLabels(ctx, a.Kind, a.Query, a.Limit, a.Offset)
		return result, false, err
	case authz.SourcingLabelsSave:
		var a LabelsSaveArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		result, err := store.SaveLabel(ctx, a.Kind, a.Label, actor)
		return result, true, err
	case authz.SourcingLabelsArchive:
		var a LabelsArchiveArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		result, err := store.ArchiveLabel(ctx, a.ID, a.Version, actor)
		return result, true, err
	}
	return nil, false, authz.ErrActionDenied
}
