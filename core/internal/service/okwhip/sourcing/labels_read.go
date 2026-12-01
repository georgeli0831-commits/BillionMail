package sourcing

import (
	"context"
	"github.com/gogf/gf/v2/database/gdb"
	"time"
)

func labelFromRow(row gdb.Record) TaxonomyLabel {
	return TaxonomyLabel{ID: row["id"].Int64(), Version: row["version"].Int(), Kind: row["kind"].String(), Label: row["label"].String(), Status: row["status"].String(), CreatedAt: row["created_at"].Int64(), UpdatedAt: row["updated_at"].Int64()}
}

func (s *Store) ListLabels(ctx context.Context, kind, query string, limit, offset int) (TaxonomyPage, error) {
	result := TaxonomyPage{List: []TaxonomyLabel{}}
	if err := s.ready(); err != nil {
		return result, err
	}
	if !taxonomyKind(kind) || !bounded(query, 0, 100) {
		return result, invalid("invalid label kind or query")
	}
	if err := validPage(limit, offset); err != nil {
		return result, err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	// strpos treats %, _ and backslashes literally rather than as SQL wildcards.
	args := []any{kind, TaxonomyKey(query)}
	where := `kind=? AND status='active' AND strpos(normalized_label,?)>0`
	total, err := s.DB.GetCount(ctx, `SELECT COUNT(*) FROM okwhip_sourcing_labels WHERE `+where, args...)
	if err != nil {
		return result, err
	}
	result.Total = total
	rows, err := s.DB.GetAll(ctx, `SELECT * FROM okwhip_sourcing_labels WHERE `+where+` ORDER BY normalized_label,id LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return result, err
	}
	for _, row := range rows {
		result.List = append(result.List, labelFromRow(row))
	}
	return result, nil
}
