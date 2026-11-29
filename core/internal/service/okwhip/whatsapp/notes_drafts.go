package whatsapp

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func (s *Store) AddNote(ctx context.Context, id int64, version int, input NoteInput, actor sourcing.Actor) (Mutation, error) {
	input.Text = strings.TrimSpace(input.Text)
	if id <= 0 || version < 1 || !oneOf(input.Direction, "inbound", "outbound", "note") || !bounded(input.Text, 1, 4000) || !validTime(input.OccurredAt, false) {
		return Mutation{}, ErrInvalid
	}
	return s.mutate(ctx, "note_add", struct {
		ID      int64
		Version int
		Input   NoteInput
	}{id, version, input}, actor, func(ctx context.Context, tx gdb.TX) (Mutation, error) {
		if _, _, err := identityTx(tx, id, version, true); err != nil {
			return Mutation{}, err
		}
		eventID, err := eventTx(tx, id, "manual_note", input, 0, actor)
		if err != nil {
			return Mutation{}, err
		}
		if err := bumpIdentity(tx, id); err != nil {
			return Mutation{}, err
		}
		return mutationTx(tx, id, eventID)
	})
}

func (s *Store) SaveDraft(ctx context.Context, id int64, version int, input DraftInput, actor sourcing.Actor) (Mutation, error) {
	if input.Purpose == "" {
		input.Purpose = "service"
	}
	if id <= 0 || version < 1 || !validDraft(input) {
		return Mutation{}, ErrInvalid
	}
	return s.mutate(ctx, "draft_save", struct {
		ID      int64
		Version int
		Input   DraftInput
	}{id, version, input}, actor, func(ctx context.Context, tx gdb.TX) (Mutation, error) {
		identity, _, err := identityTx(tx, id, version, true)
		if err != nil {
			return Mutation{}, err
		}
		if !identity.DraftAllowed {
			return Mutation{}, ErrBlocked
		}
		now := time.Now().Unix()
		draftID := input.ID
		if draftID == 0 {
			row, err := tx.GetOne(`INSERT INTO okwhip_whatsapp_drafts(identity_id,kind,purpose,text,caption,image_url,language,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?) RETURNING id`, id, input.Kind, input.Purpose, input.Text, input.Caption, input.ImageURL, input.Language, now, now)
			if err != nil {
				return Mutation{}, err
			}
			draftID = row["id"].Int64()
		} else {
			row, err := tx.GetOne(`SELECT version FROM okwhip_whatsapp_drafts WHERE id=? AND identity_id=? FOR UPDATE`, draftID, id)
			if err != nil {
				return Mutation{}, err
			}
			if row.IsEmpty() {
				return Mutation{}, ErrNotFound
			}
			if row["version"].Int() != input.Version {
				return Mutation{}, ErrConflict
			}
			if _, err := tx.Exec(`UPDATE okwhip_whatsapp_drafts SET version=version+1,kind=?,purpose=?,text=?,caption=?,image_url=?,language=?,updated_at=? WHERE id=?`, input.Kind, input.Purpose, input.Text, input.Caption, input.ImageURL, input.Language, now, draftID); err != nil {
				return Mutation{}, err
			}
		}
		if err := bumpIdentity(tx, id); err != nil {
			return Mutation{}, err
		}
		if _, err := eventTx(tx, id, "draft_saved", NoteInput{Direction: "note", Text: "人工保存草稿，未发送"}, draftID, actor); err != nil {
			return Mutation{}, err
		}
		return mutationTx(tx, id, draftID)
	})
}
