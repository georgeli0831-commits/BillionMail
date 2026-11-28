package suppression

import (
	"context"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

// D1Entry accepts rows exported from outreach_suppressions. Historical authors,
// sources and times remain separate from the administrator performing import.
type D1Entry struct {
	Input
	ID        string `json:"id"`
	CreatedAt string `json:"created_at"`
	CreatedBy string `json:"created_by"`
}

func (s *Store) ImportD1(ctx context.Context, entries []D1Entry, actor Actor) (Result, error) {
	if !Enabled() {
		return Result{}, ErrDisabled
	}
	if len(entries) > 10000 {
		return Result{}, &ValidationError{"D1 import is limited to 10000 entries"}
	}
	normalized := make([]D1Entry, len(entries))
	times := make([]int64, len(entries))
	for index, entry := range entries {
		input, err := validateInput(entry.Input)
		if err != nil {
			return Result{}, err
		}
		created, err := time.Parse(time.RFC3339Nano, entry.CreatedAt)
		if err != nil || created.Unix() <= 0 || strings.TrimSpace(entry.CreatedBy) == "" || len(entry.CreatedBy) > 256 || len(entry.ID) > 128 {
			return Result{}, &ValidationError{"each D1 row requires its original created_at and created_by"}
		}
		entry.Input = input
		normalized[index], times[index] = entry, created.Unix()
	}
	return s.mutate(ctx, "import_d1", normalized, actor, func(tx gdb.TX) (Result, error) {
		result := Result{Entries: []Entry{}}
		for index, entry := range normalized {
			stored, err := insertTx(tx, entry.Input, times[index], entry.CreatedBy)
			if err != nil {
				return Result{}, err
			}
			result.Entries = append(result.Entries, stored)
		}
		return result, nil
	})
}
