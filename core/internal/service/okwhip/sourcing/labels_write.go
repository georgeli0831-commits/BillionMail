package sourcing

import (
	"context"
	"github.com/gogf/gf/v2/database/gdb"
	"time"
)

// Labels are a UI-managed reusable vocabulary. They confer no buyer, email,
// consent, verification or approval status and never modify saved snapshots.
func (s *Store) SaveLabel(ctx context.Context, kind, value string, actor Actor) (TaxonomyLabel, error) {
	if !actor.Owner || actor.Source != "ui" || !taxonomyKind(kind) {
		return TaxonomyLabel{}, invalid("labels require the owner UI")
	}
	label, key, err := taxonomyLabel(value)
	if err != nil {
		return TaxonomyLabel{}, err
	}
	input := struct{ Kind, Label string }{kind, label}
	return mutate(ctx, s, "taxonomy_save", input, actor, func(ctx context.Context, tx gdb.TX) (TaxonomyLabel, error) {
		row, err := tx.GetOne(`SELECT * FROM okwhip_sourcing_labels WHERE kind=? AND normalized_label=? FOR UPDATE`, kind, key)
		if err != nil {
			return TaxonomyLabel{}, err
		}
		if !row.IsEmpty() && row["status"].String() == "active" {
			return labelFromRow(row), nil
		}
		now := time.Now().Unix()
		if !row.IsEmpty() {
			row, err = tx.GetOne(`UPDATE okwhip_sourcing_labels SET status='active',version=version+1,updated_at=? WHERE id=? RETURNING *`, now, row["id"].Int64())
		} else {
			count, countErr := tx.GetCount(`SELECT COUNT(*) FROM okwhip_sourcing_labels WHERE kind=?`, kind)
			if countErr != nil {
				return TaxonomyLabel{}, countErr
			}
			if count >= 2000 {
				return TaxonomyLabel{}, invalid("label vocabulary is full")
			}
			row, err = tx.GetOne(`INSERT INTO okwhip_sourcing_labels(kind,normalized_label,label,created_by,created_at,updated_at) VALUES (?,?,?,?,?,?) RETURNING *`, kind, key, label, actor.ID, now, now)
		}
		if err != nil {
			return TaxonomyLabel{}, err
		}
		return labelFromRow(row), nil
	})
}

func (s *Store) ArchiveLabel(ctx context.Context, id int64, version int, actor Actor) (TaxonomyLabel, error) {
	if !actor.Owner || actor.Source != "ui" || id <= 0 || version < 1 {
		return TaxonomyLabel{}, invalid("label id, version and owner UI required")
	}
	input := struct {
		ID      int64
		Version int
	}{id, version}
	return mutate(ctx, s, "taxonomy_archive", input, actor, func(ctx context.Context, tx gdb.TX) (TaxonomyLabel, error) {
		row, err := tx.GetOne(`SELECT * FROM okwhip_sourcing_labels WHERE id=? FOR UPDATE`, id)
		if err != nil {
			return TaxonomyLabel{}, err
		}
		if row.IsEmpty() {
			return TaxonomyLabel{}, ErrNotFound
		}
		if row["version"].Int() != version {
			return TaxonomyLabel{}, ErrConflict
		}
		if row["status"].String() == "archived" {
			return labelFromRow(row), nil
		}
		row, err = tx.GetOne(`UPDATE okwhip_sourcing_labels SET status='archived',version=version+1,updated_at=? WHERE id=? RETURNING *`, time.Now().Unix(), id)
		if err != nil {
			return TaxonomyLabel{}, err
		}
		return labelFromRow(row), nil
	})
}
