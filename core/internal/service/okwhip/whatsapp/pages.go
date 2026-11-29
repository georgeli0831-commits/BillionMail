package whatsapp

import (
	"context"
	"github.com/gogf/gf/v2/database/gdb"
)

func timelineTx(tx gdb.TX, id int64, limit, offset int) (Page[Event], error) {
	page := Page[Event]{List: []Event{}}
	rows, err := tx.GetAll(`SELECT * FROM okwhip_whatsapp_events WHERE identity_id=? ORDER BY id DESC LIMIT ? OFFSET ?`, id, limit, offset)
	if err != nil {
		return page, err
	}
	for _, row := range rows {
		page.List = append(page.List, Event{ID: row["id"].Int64(), IdentityID: id, Kind: row["kind"].String(), Source: row["source"].String(), Actor: row["actor"].String(), Direction: row["direction"].String(), Text: row["text"].String(), RelatedID: row["related_id"].Int64(), OccurredAt: row["occurred_at"].Int64(), CreatedAt: row["created_at"].Int64(), UpdatedAt: row["updated_at"].Int64()})
	}
	count, err := tx.GetCount(`SELECT COUNT(*) FROM okwhip_whatsapp_events WHERE identity_id=?`, id)
	page.Total = int(count)
	return page, err
}

func draftsTx(tx gdb.TX, id int64, limit, offset int) (Page[Draft], error) {
	page := Page[Draft]{List: []Draft{}}
	rows, err := tx.GetAll(`SELECT * FROM okwhip_whatsapp_drafts WHERE identity_id=? ORDER BY id DESC LIMIT ? OFFSET ?`, id, limit, offset)
	if err != nil {
		return page, err
	}
	for _, row := range rows {
		page.List = append(page.List, Draft{DraftInput: DraftInput{ID: row["id"].Int64(), Version: row["version"].Int(), Kind: row["kind"].String(), Purpose: row["purpose"].String(), Text: row["text"].String(), Caption: row["caption"].String(), ImageURL: row["image_url"].String(), Language: row["language"].String()}, IdentityID: id, Source: row["source"].String(), Status: row["status"].String(), CreatedAt: row["created_at"].Int64(), UpdatedAt: row["updated_at"].Int64()})
	}
	count, err := tx.GetCount(`SELECT COUNT(*) FROM okwhip_whatsapp_drafts WHERE identity_id=?`, id)
	page.Total = int(count)
	return page, err
}

func tasksTx(tx gdb.TX, id int64, status string, limit, offset int) (Page[Task], error) {
	page := Page[Task]{List: []Task{}}
	rows, err := tx.GetAll(`SELECT * FROM okwhip_whatsapp_tasks WHERE identity_id=? AND (?='' OR status=?) ORDER BY id DESC LIMIT ? OFFSET ?`, id, status, status, limit, offset)
	if err != nil {
		return page, err
	}
	for _, row := range rows {
		page.List = append(page.List, Task{TaskInput: TaskInput{ID: row["id"].Int64(), Version: row["version"].Int(), Title: row["title"].String(), DueAt: row["due_at"].Int64()}, IdentityID: id, Status: row["status"].String(), Source: row["source"].String(), CreatedAt: row["created_at"].Int64(), UpdatedAt: row["updated_at"].Int64()})
	}
	count, err := tx.GetCount(`SELECT COUNT(*) FROM okwhip_whatsapp_tasks WHERE identity_id=? AND (?='' OR status=?)`, id, status, status)
	page.Total = int(count)
	return page, err
}

func (s *Store) Timeline(ctx context.Context, id int64, limit, offset int) (Page[Event], error) {
	page := Page[Event]{List: []Event{}}
	if id <= 0 || !validPage(limit, offset) {
		return page, ErrInvalid
	}
	err := s.read(ctx, func(ctx context.Context, tx gdb.TX) error {
		if _, _, err := identityTx(tx, id, 0, false); err != nil {
			return err
		}
		var err error
		page, err = timelineTx(tx, id, limit, offset)
		return err
	})
	return page, err
}

func (s *Store) Drafts(ctx context.Context, id int64, limit, offset int) (Page[Draft], error) {
	page := Page[Draft]{List: []Draft{}}
	if id <= 0 || !validPage(limit, offset) {
		return page, ErrInvalid
	}
	err := s.read(ctx, func(ctx context.Context, tx gdb.TX) error {
		if _, _, err := identityTx(tx, id, 0, false); err != nil {
			return err
		}
		var err error
		page, err = draftsTx(tx, id, limit, offset)
		return err
	})
	return page, err
}

func (s *Store) Tasks(ctx context.Context, id int64, status string, limit, offset int) (Page[Task], error) {
	page := Page[Task]{List: []Task{}}
	if id <= 0 || !validPage(limit, offset) || !oneOf(status, "", "open", "done") {
		return page, ErrInvalid
	}
	err := s.read(ctx, func(ctx context.Context, tx gdb.TX) error {
		if _, _, err := identityTx(tx, id, 0, false); err != nil {
			return err
		}
		var err error
		page, err = tasksTx(tx, id, status, limit, offset)
		return err
	})
	return page, err
}
