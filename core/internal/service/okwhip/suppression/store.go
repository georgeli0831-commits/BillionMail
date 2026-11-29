package suppression

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

type Store struct{ DB gdb.DB }

type Entry struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Value     string `json:"value"`
	Reason    string `json:"reason"`
	Source    string `json:"source"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
	CreatedBy string `json:"created_by"`
}

type Input struct {
	Kind   string `json:"kind"`
	Value  string `json:"value"`
	Reason string `json:"reason"`
	Source string `json:"source"`
}

type Actor struct {
	ID             int64
	IdempotencyKey string
	// Label and AfterTx are supplied only by trusted application adapters, never
	// decoded from the public/UI input. Zero values preserve the original path.
	Label   string
	AfterTx func(context.Context, gdb.TX, Result) error
}

type Result struct {
	Entries []Entry `json:"entries"`
	Removed bool    `json:"removed"`
}

type Page struct {
	List  []Entry `json:"list"`
	Total int     `json:"total"`
}

func NewStore(db gdb.DB) *Store { return &Store{DB: db} }

func entryFromRow(row gdb.Record) Entry {
	return Entry{ID: row["id"].Int64(), Kind: row["kind"].String(), Value: row["value"].String(),
		Reason: row["reason"].String(), Source: row["source"].String(), CreatedAt: row["created_at"].Int64(),
		UpdatedAt: row["updated_at"].Int64(), CreatedBy: row["created_by"].String()}
}

func validateInput(input Input) (Input, error) {
	key, err := Normalize(input.Kind, input.Value)
	if err != nil {
		return input, err
	}
	input.Value, input.Reason, input.Source = key, strings.TrimSpace(input.Reason), strings.TrimSpace(input.Source)
	if input.Reason == "" || len(input.Reason) > 500 || input.Source == "" || len(input.Source) > 64 {
		return input, &ValidationError{"reason (1–500 bytes) and source (1–64 bytes) are required"}
	}
	return input, nil
}

func insertTx(tx gdb.TX, input Input, createdAt int64, createdBy string) (Entry, error) {
	_, err := tx.Exec(`INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by)
 VALUES (?,?,?,?,?,?,?) ON CONFLICT(kind,value) DO NOTHING`, input.Kind, input.Value, input.Reason, input.Source, createdAt, createdAt, createdBy)
	if err != nil {
		return Entry{}, err
	}
	row, err := tx.GetOne(`SELECT * FROM okwhip_suppressions WHERE kind=? AND value=?`, input.Kind, input.Value)
	if err == nil && row.IsEmpty() {
		err = errors.New("suppression insert returned no row")
	}
	return entryFromRow(row), err
}

func (s *Store) Add(ctx context.Context, input Input, actor Actor) (Entry, error) {
	if !Enabled() {
		return Entry{}, ErrDisabled
	}
	input, err := validateInput(input)
	if err != nil {
		return Entry{}, err
	}
	result, err := s.mutate(ctx, "add", input, actor, func(tx gdb.TX) (Result, error) {
		label := fmt.Sprint(actor.ID)
		if actor.Label != "" {
			label = actor.Label
		}
		entry, err := insertTx(tx, input, time.Now().Unix(), label)
		return Result{Entries: []Entry{entry}}, err
	})
	if err != nil {
		return Entry{}, err
	}
	return result.Entries[0], nil
}

// Remove is deliberately absent from MCP tools. An owner must confirm in the UI.
func (s *Store) Remove(ctx context.Context, id int64, confirmed bool, actor Actor) (Result, error) {
	if !Enabled() {
		return Result{}, ErrDisabled
	}
	if id <= 0 || !confirmed {
		return Result{}, &ValidationError{"explicit removal confirmation and a valid id are required"}
	}
	return s.mutate(ctx, "remove", id, actor, func(tx gdb.TX) (Result, error) {
		row, err := tx.GetOne(`DELETE FROM okwhip_suppressions WHERE id=? RETURNING *`, id)
		if err != nil {
			return Result{}, err
		}
		result := Result{Entries: []Entry{}, Removed: !row.IsEmpty()}
		if !row.IsEmpty() {
			result.Entries = append(result.Entries, entryFromRow(row))
		}
		return result, nil
	})
}

func (s *Store) List(ctx context.Context, query string, limit, offset int) (Page, error) {
	page := Page{List: []Entry{}}
	if !Enabled() {
		return page, ErrDisabled
	}
	if len(query) > 320 || limit < 1 || limit > 50 || offset < 0 || offset > 1000000 {
		return page, &ValidationError{"invalid search or pagination"}
	}
	query = strings.ToLower(strings.TrimSpace(query))
	if key, err := Normalize("email", query); err == nil {
		query = key
	} else if key, err := Normalize("domain", query); err == nil {
		query = key
	}
	if s == nil || s.DB == nil {
		return page, errors.New("missing suppression database")
	}
	rows, err := s.DB.GetAll(ctx, `SELECT * FROM okwhip_suppressions WHERE strpos(value,?)>0 ORDER BY id DESC LIMIT ? OFFSET ?`, query, limit, offset)
	if err != nil {
		return page, err
	}
	for _, row := range rows {
		page.List = append(page.List, entryFromRow(row))
	}
	page.Total, err = s.DB.GetCount(ctx, `SELECT COUNT(*) FROM okwhip_suppressions WHERE strpos(value,?)>0`, query)
	return page, err
}
