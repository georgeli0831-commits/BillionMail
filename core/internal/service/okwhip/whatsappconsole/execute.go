package whatsappconsole

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"context"
	"fmt"
	"github.com/gogf/gf/v2/database/gdb"
)

type AfterTx func(context.Context, gdb.TX, any) error

func ReadOnly(action authz.Action) bool {
	switch action {
	case authz.WhatsAppMetadata, authz.WhatsAppIdentitiesList, authz.WhatsAppIdentitiesGet, authz.WhatsAppTimelineList, authz.WhatsAppDraftsList, authz.WhatsAppTasksList:
		return true
	}
	return false
}

// Trusted adapters supply the principal and action. User JSON cannot set owner,
// channel, sender, verified identity, delivery state, or provider credentials.
func Execute(ctx context.Context, db gdb.DB, principal authz.Principal, action authz.Action, raw []byte, after AfterTx) (any, bool, error) {
	if !authz.WhatsAppAvailable() {
		return nil, false, whatsapp.ErrDisabled
	}
	if err := authz.Authorize(ctx, db, principal, action); err != nil {
		return nil, false, err
	}
	if principal.Channel == "mcp" && (action == authz.WhatsAppIdentitiesUpdate || !ReadOnly(action) && after == nil) {
		return nil, false, authz.ErrActionDenied
	}
	actor := sourcing.Actor{ID: principal.AccountID, Label: fmt.Sprintf("ui:%d", principal.AccountID), Source: "ui", Owner: principal.Channel == "ui", AfterTx: after}
	if principal.Channel == "mcp" {
		actor.Label = fmt.Sprintf("mcp:%s:%d", principal.ClientID, principal.TokenID)
		actor.Source = "mcp"
	}
	s := whatsapp.NewStore(db)
	switch action {
	case authz.WhatsAppMetadata:
		var a EmptyArgs
		if err := decode(raw, &a); err != nil {
			return nil, false, err
		}
		return whatsapp.Metadata(), false, nil
	case authz.WhatsAppIdentitiesList:
		var a whatsapp.ListInput
		if err := decode(raw, &a); err != nil {
			return nil, false, err
		}
		r, e := s.List(ctx, a)
		return r, false, e
	case authz.WhatsAppIdentitiesGet:
		var a IDArgs
		if err := decode(raw, &a); err != nil {
			return nil, false, err
		}
		r, e := s.Get(ctx, a.ID)
		return r, false, e
	case authz.WhatsAppIdentitiesCreate:
		var a CreateArgs
		if err := decode(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, e := s.CreateIdentity(ctx, a.Identity, actor)
		return r, true, e
	case authz.WhatsAppIdentitiesUpdate:
		var a ProfileArgs
		if err := decode(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, e := s.UpdateIdentity(ctx, a.ID, a.Version, a.Profile, actor)
		return r, true, e
	case authz.WhatsAppIdentitiesConsent:
		var a ConsentArgs
		if err := decode(raw, &a); err != nil {
			return nil, true, err
		}
		if principal.Channel == "mcp" && a.Consent.Status != "opted_out" {
			return nil, true, authz.ErrActionDenied
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, e := s.SetConsent(ctx, a.ID, a.Version, a.Consent, actor)
		return r, true, e
	case authz.WhatsAppIdentitiesBlock:
		var a BlockArgs
		if err := decode(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, e := s.Block(ctx, a.ID, a.Version, a.Reason, actor)
		return r, true, e
	case authz.WhatsAppNotesAdd:
		var a NoteArgs
		if err := decode(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, e := s.AddNote(ctx, a.ID, a.Version, a.Note, actor)
		return r, true, e
	case authz.WhatsAppDraftsSave:
		var a DraftArgs
		if err := decode(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, e := s.SaveDraft(ctx, a.ID, a.Version, a.Draft, actor)
		return r, true, e
	case authz.WhatsAppTasksSave:
		var a TaskArgs
		if err := decode(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, e := s.SaveTask(ctx, a.ID, a.Version, a.Task, actor)
		return r, true, e
	case authz.WhatsAppTasksComplete:
		var a CompleteArgs
		if err := decode(raw, &a); err != nil {
			return nil, true, err
		}
		actor.IdempotencyKey = a.IdempotencyKey
		r, e := s.CompleteTask(ctx, a.ID, a.Version, a.TaskID, a.TaskVersion, actor)
		return r, true, e
	case authz.WhatsAppTimelineList, authz.WhatsAppDraftsList:
		var a PageArgs
		if err := decode(raw, &a); err != nil {
			return nil, false, err
		}
		if action == authz.WhatsAppTimelineList {
			r, e := s.Timeline(ctx, a.ID, a.Limit, a.Offset)
			return r, false, e
		}
		r, e := s.Drafts(ctx, a.ID, a.Limit, a.Offset)
		return r, false, e
	case authz.WhatsAppTasksList:
		var a TasksArgs
		if err := decode(raw, &a); err != nil {
			return nil, false, err
		}
		r, e := s.Tasks(ctx, a.ID, a.Status, a.Limit, a.Offset)
		return r, false, e
	}
	return nil, false, authz.ErrActionDenied
}
