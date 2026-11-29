package whatsappacquire

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"time"
)

var runID = regexp.MustCompile(`^[0-9a-f]{32}$`)

func (s *Store) readRun(ctx context.Context, id string) (Run, string, error) {
	if err := s.ready(); err != nil {
		return Run{}, "", err
	}
	if !runID.MatchString(id) {
		return Run{}, "", &sourcing.ValidationError{Message: "invalid WhatsApp acquisition run id"}
	}
	row, err := s.DB.GetOne(ctx, `SELECT data,cursor_secret FROM okwhip_whatsapp_acquire_runs WHERE id=?`, id)
	if err != nil {
		return Run{}, "", err
	}
	if row.IsEmpty() {
		return Run{}, "", ErrNotFound
	}
	var run Run
	if err := json.Unmarshal(row["data"].Bytes(), &run); err != nil {
		return Run{}, "", err
	}
	secret := row["cursor_secret"].String()
	key, err := hex.DecodeString(secret)
	if err != nil || len(key) != 32 || run.ID != id || run.Version != 1 {
		return Run{}, "", errors.New("invalid stored WhatsApp acquisition snapshot")
	}
	return run, secret, nil
}

func (s *Store) Get(ctx context.Context, id string) (Run, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	run, _, err := s.readRun(ctx, id)
	return run, err
}

func (s *Store) Results(ctx context.Context, id, cursor string, limit int) (Page, error) {
	if limit < 1 || limit > 50 {
		return Page{}, &sourcing.ValidationError{Message: "acquisition page limit must be 1–50"}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	run, secret, err := s.readRun(ctx, id)
	if err != nil {
		return Page{}, err
	}
	page := Page{Run: run, Hits: []Hit{}, Unknowns: []Hit{}, Total: run.Counts.Matched + run.Counts.Unknown}
	offset, err := readCursor(id, cursor, secret, page.Total)
	if err != nil {
		return Page{}, err
	}
	rows, err := s.DB.GetAll(ctx, `SELECT data FROM okwhip_whatsapp_acquire_hits WHERE run_id=? AND ordinal>=? ORDER BY ordinal LIMIT ?`, id, offset, limit)
	if err != nil {
		return Page{}, err
	}
	for _, row := range rows {
		var hit Hit
		if err := json.Unmarshal(row["data"].Bytes(), &hit); err != nil {
			return Page{}, err
		}
		if hit.Classification == "matched" {
			page.Hits = append(page.Hits, hit)
		} else {
			page.Unknowns = append(page.Unknowns, hit)
		}
	}
	next := offset + len(rows)
	if next < page.Total {
		page.NextCursor = makeCursor(id, next, secret)
	}
	return page, nil
}
