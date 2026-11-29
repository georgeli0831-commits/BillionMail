package acquisitionconsole

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/strictjson"
	"billionmail-core/internal/service/okwhip/whatsappacquire"
	"billionmail-core/internal/service/okwhip/whatsapptransfer"
	"context"
	"fmt"
	"github.com/gogf/gf/v2/database/gdb"
)

type AfterTx func(context.Context, gdb.TX, any) error

func Execute(ctx context.Context, db gdb.DB, p authz.Principal, action authz.Action, raw []byte, after AfterTx) (any, bool, error) {
	if !authz.WhatsAppAcquisitionAvailable() {
		return nil, false, whatsappacquire.ErrDisabled
	}
	if err := authz.Authorize(ctx, db, p, action); err != nil {
		return nil, false, err
	}
	write := action == authz.WhatsAppAcquisitionStart || action == authz.WhatsAppAcquisitionTransfer
	if p.Channel == "mcp" && (action == authz.WhatsAppAcquisitionTransfer || write && after == nil) {
		return nil, false, authz.ErrActionDenied
	}
	if len(raw) == 0 || len(raw) > 64*1024 {
		return nil, false, strictjson.ErrInvalid
	}
	actor := sourcing.Actor{ID: p.AccountID, Label: fmt.Sprintf("ui:%d", p.AccountID), Source: "ui", Owner: p.Channel == "ui"}
	if p.Channel == "mcp" {
		actor.Label = fmt.Sprintf("mcp:%s:%d", p.ClientID, p.TokenID)
		actor.Source = "mcp"
	}
	actor.AfterTx = func(ctx context.Context, tx gdb.TX, result any) error {
		if !authz.WhatsAppAcquisitionAvailable() {
			return whatsappacquire.ErrDisabled
		}
		if err := authz.Authorize(ctx, db, p, action); err != nil {
			return err
		}
		if after != nil {
			return after(ctx, tx, result)
		}
		return nil
	}
	store := whatsappacquire.NewStore(db)
	switch action {
	case authz.WhatsAppAcquisitionStart:
		var a StartArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, e := store.Start(ctx, a.Input, a.Limit, actor)
		return r, true, e
	case authz.WhatsAppAcquisitionGet:
		var a GetArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, false, err
		}
		r, e := store.Get(ctx, a.RunID)
		return r, false, e
	case authz.WhatsAppAcquisitionResults:
		var a ResultsArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, false, err
		}
		r, e := store.Results(ctx, a.RunID, a.Cursor, a.Limit)
		return r, false, e
	case authz.WhatsAppAcquisitionTransfer:
		var a TransferArgs
		if err := strictjson.DecodeNested(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, e := whatsapptransfer.NewStore(db).Transfer(ctx, a.Input, actor)
		return r, true, e
	}
	return nil, false, authz.ErrActionDenied
}
