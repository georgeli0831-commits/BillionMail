package whatsapp

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func (s *Store) SaveTask(ctx context.Context, id int64, version int, input TaskInput, actor sourcing.Actor) (Mutation, error) {
	if id <= 0 || version < 1 || !validTask(input) {
		return Mutation{}, ErrInvalid
	}
	return s.mutate(ctx, "task_save", struct {
		ID      int64
		Version int
		Input   TaskInput
	}{id, version, input}, actor, func(ctx context.Context, tx gdb.TX) (Mutation, error) {
		if _, _, err := identityTx(tx, id, version, true); err != nil {
			return Mutation{}, err
		}
		now := time.Now().Unix()
		taskID := input.ID
		if taskID == 0 {
			row, err := tx.GetOne(`INSERT INTO okwhip_whatsapp_tasks(identity_id,title,due_at,created_at,updated_at) VALUES (?,?,?,?,?) RETURNING id`, id, input.Title, input.DueAt, now, now)
			if err != nil {
				return Mutation{}, err
			}
			taskID = row["id"].Int64()
		} else {
			row, err := tx.GetOne(`SELECT version,status FROM okwhip_whatsapp_tasks WHERE id=? AND identity_id=? FOR UPDATE`, taskID, id)
			if err != nil {
				return Mutation{}, err
			}
			if row.IsEmpty() {
				return Mutation{}, ErrNotFound
			}
			if row["version"].Int() != input.Version || row["status"].String() != "open" {
				return Mutation{}, ErrConflict
			}
			if _, err := tx.Exec(`UPDATE okwhip_whatsapp_tasks SET version=version+1,title=?,due_at=?,updated_at=? WHERE id=?`, input.Title, input.DueAt, now, taskID); err != nil {
				return Mutation{}, err
			}
		}
		if err := bumpIdentity(tx, id); err != nil {
			return Mutation{}, err
		}
		if _, err := eventTx(tx, id, "task_saved", NoteInput{Direction: "note", Text: "人工保存跟进待办"}, taskID, actor); err != nil {
			return Mutation{}, err
		}
		return mutationTx(tx, id, taskID)
	})
}

func (s *Store) CompleteTask(ctx context.Context, id int64, version int, taskID int64, taskVersion int, actor sourcing.Actor) (Mutation, error) {
	if id <= 0 || version < 1 || taskID <= 0 || taskVersion < 1 {
		return Mutation{}, ErrInvalid
	}
	return s.mutate(ctx, "task_complete", struct {
		ID          int64
		Version     int
		TaskID      int64
		TaskVersion int
	}{id, version, taskID, taskVersion}, actor, func(ctx context.Context, tx gdb.TX) (Mutation, error) {
		if _, _, err := identityTx(tx, id, version, true); err != nil {
			return Mutation{}, err
		}
		row, err := tx.GetOne(`SELECT version,status FROM okwhip_whatsapp_tasks WHERE id=? AND identity_id=? FOR UPDATE`, taskID, id)
		if err != nil {
			return Mutation{}, err
		}
		if row.IsEmpty() {
			return Mutation{}, ErrNotFound
		}
		if row["version"].Int() != taskVersion {
			return Mutation{}, ErrConflict
		}
		if row["status"].String() != "done" {
			if _, err := tx.Exec(`UPDATE okwhip_whatsapp_tasks SET status='done',version=version+1,updated_at=? WHERE id=?`, time.Now().Unix(), taskID); err != nil {
				return Mutation{}, err
			}
			if err := bumpIdentity(tx, id); err != nil {
				return Mutation{}, err
			}
			if _, err := eventTx(tx, id, "task_completed", NoteInput{Direction: "note", Text: "人工标记跟进待办已完成"}, taskID, actor); err != nil {
				return Mutation{}, err
			}
		}
		return mutationTx(tx, id, taskID)
	})
}
