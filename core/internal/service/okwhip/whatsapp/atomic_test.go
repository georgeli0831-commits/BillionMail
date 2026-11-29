package whatsapp

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gogf/gf/v2/database/gdb"
)

func TestPostgresAuditFailureRollsBackAndReplayFinishesAtomically(t *testing.T) {
	s, _, company := fixture(t)
	ctx := context.Background()
	a := agent("create-atomic")
	a.AfterTx = func(ctx context.Context, tx gdb.TX, result any) error {
		if _, ok := result.(Mutation); !ok {
			t.Fatal("unexpected audit result")
		}
		return errors.New("synthetic audit failure")
	}
	if _, err := s.CreateIdentity(ctx, input(company.Company.ID), a); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	for _, table := range []string{"okwhip_whatsapp_identities", "okwhip_whatsapp_events", "okwhip_whatsapp_audit"} {
		if count(t, s.DB, table) != 0 {
			t.Fatal("failed audit left partial workspace", table)
		}
	}
	var calls atomic.Int32
	a.AfterTx = func(context.Context, gdb.TX, any) error { calls.Add(1); return nil }
	created, err := s.CreateIdentity(ctx, input(company.Company.ID), a)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := s.CreateIdentity(ctx, input(company.Company.ID), a)
	if err != nil || replayed.Identity.ID != created.Identity.ID || calls.Load() != 2 || count(t, s.DB, "okwhip_whatsapp_identities") != 1 || count(t, s.DB, "okwhip_whatsapp_events") != 1 || count(t, s.DB, "okwhip_whatsapp_audit") != 1 {
		t.Fatal("replay duplicated data or skipped atomic MCP audit", replayed, err)
	}
	different := input(company.Company.ID)
	different.DisplayName = "Different same key"
	if _, err := s.CreateIdentity(ctx, different, a); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	a.IdempotencyKey = "note-atomic-failure"
	a.AfterTx = func(context.Context, gdb.TX, any) error { return errors.New("audit rollback") }
	if _, err := s.AddNote(ctx, created.Identity.ID, 1, NoteInput{Direction: "note", Text: "must rollback"}, a); err == nil {
		t.Fatal("failed hook accepted")
	}
	detail, err := s.Get(ctx, created.Identity.ID)
	if err != nil || detail.Identity.Version != 1 || detail.Timeline.Total != 1 {
		t.Fatal(detail, err)
	}
}

func TestPostgresMCPActorRequiresAuditAndCannotClaimOwner(t *testing.T) {
	s, _, company := fixture(t)
	ctx := context.Background()
	a := agent("missing-audit-hook")
	a.AfterTx = nil
	if _, err := s.CreateIdentity(ctx, input(company.Company.ID), a); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	a = agent("forged-owner-actor")
	a.Owner = true
	if _, err := s.CreateIdentity(ctx, input(company.Company.ID), a); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if count(t, s.DB, "okwhip_whatsapp_identities") != 0 {
		t.Fatal("invalid trusted actor wrote")
	}
}

func TestPostgresConcurrentIdempotencyAndExpectedVersion(t *testing.T) {
	s, _, company := fixture(t)
	ctx := context.Background()
	const workers = 8
	var wg sync.WaitGroup
	results := make(chan Mutation, workers)
	failures := make(chan error, workers)
	for n := 0; n < workers; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := s.CreateIdentity(ctx, input(company.Company.ID), owner("same-concurrent-create"))
			results <- r
			failures <- err
		}()
	}
	wg.Wait()
	close(results)
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	var id int64
	for result := range results {
		if id == 0 {
			id = result.Identity.ID
		}
		if result.Identity.ID != id {
			t.Fatal("duplicate identity per intent")
		}
	}
	if count(t, s.DB, "okwhip_whatsapp_identities") != 1 || count(t, s.DB, "okwhip_whatsapp_audit") != 1 {
		t.Fatal("duplicate concurrent write")
	}
	wins := make(chan error, 2)
	for _, key := range []string{"concurrent-note-a", "concurrent-note-b"} {
		wg.Add(1)
		go func(key string) {
			defer wg.Done()
			_, err := s.AddNote(ctx, id, 1, NoteInput{Direction: "note", Text: "Versioned manual note"}, owner(key))
			wins <- err
		}(key)
	}
	wg.Wait()
	close(wins)
	success, conflict := 0, 0
	for err := range wins {
		if err == nil {
			success++
		} else if errors.Is(err, ErrConflict) {
			conflict++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatal("expected-version lost update", success, conflict)
	}
	detail, err := s.Get(ctx, id)
	if err != nil || detail.Identity.Version != 2 || detail.Timeline.Total != 2 {
		t.Fatal(detail, err)
	}
}
