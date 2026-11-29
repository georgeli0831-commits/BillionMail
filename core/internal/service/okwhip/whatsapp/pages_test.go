package whatsapp

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestPostgresBoundedDetailAndPagination(t *testing.T) {
	s, _, company := fixture(t)
	ctx := context.Background()
	i := identity(t, s, company.Company.ID)
	for n := 0; n < 55; n++ {
		r, err := s.AddNote(ctx, i.ID, i.Version, NoteInput{Direction: "note", Text: fmt.Sprintf("Synthetic note %d", n)}, owner(fmt.Sprintf("paged-note-%d", n)))
		if err != nil {
			t.Fatal(err)
		}
		i = r.Identity
	}
	detail, err := s.Get(ctx, i.ID)
	if err != nil || detail.Timeline.Total != 56 || len(detail.Timeline.List) != 50 {
		t.Fatal(detail, err)
	}
	second, err := s.Timeline(ctx, i.ID, 10, 50)
	if err != nil || second.Total != 56 || len(second.List) != 6 {
		t.Fatal(second, err)
	}
	if second.List[0].ID >= detail.Timeline.List[49].ID {
		t.Fatal("pagination repeated records")
	}
	page, err := s.List(ctx, ListInput{Query: "SYNTHETIC", Limit: 1})
	if err != nil || page.Total != 1 || len(page.List) != 1 {
		t.Fatal(page, err)
	}
	none, err := s.List(ctx, ListInput{CompanyID: 99999, Limit: 50})
	if err != nil || none.Total != 0 || len(none.List) != 0 {
		t.Fatal(none, err)
	}
	for _, limit := range []int{0, 51} {
		if _, err := s.Timeline(ctx, i.ID, limit, 0); !errors.Is(err, ErrInvalid) {
			t.Fatal(err)
		}
	}
	if _, err := s.Tasks(ctx, i.ID, "sent", 50, 0); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, 99999); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	execSQL(t, s.DB, `DROP TABLE okwhip_whatsapp_tasks`)
	if _, err := s.Get(ctx, i.ID); !errors.Is(err, ErrUnavailable) || err.Error() != "WhatsApp workspace storage unavailable" {
		t.Fatal("storage errors exposed query or data", err)
	}
}

func TestPostgresDraftAndTaskUpdateVersions(t *testing.T) {
	s, _, company := fixture(t)
	ctx := context.Background()
	i := identity(t, s, company.Company.ID)
	draft, err := s.SaveDraft(ctx, i.ID, i.Version, DraftInput{Kind: "text", Text: "Version one"}, owner("draft-v1"))
	if err != nil {
		t.Fatal(err)
	}
	updated, err := s.SaveDraft(ctx, i.ID, draft.Identity.Version, DraftInput{ID: draft.RelatedID, Version: 1, Kind: "text", Text: "Version two"}, owner("draft-v2"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveDraft(ctx, i.ID, updated.Identity.Version, DraftInput{ID: draft.RelatedID, Version: 1, Kind: "text", Text: "Old version"}, owner("draft-stale")); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	task, err := s.SaveTask(ctx, i.ID, updated.Identity.Version, TaskInput{Title: "Task one"}, owner("task-version1"))
	if err != nil {
		t.Fatal(err)
	}
	task2, err := s.SaveTask(ctx, i.ID, task.Identity.Version, TaskInput{ID: task.RelatedID, Version: 1, Title: "Task two"}, owner("task-version2"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompleteTask(ctx, i.ID, task2.Identity.Version, task.RelatedID, 1, owner("task-stale")); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	done, err := s.CompleteTask(ctx, i.ID, task2.Identity.Version, task.RelatedID, 2, owner("task-done"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveTask(ctx, i.ID, done.Identity.Version, TaskInput{ID: task.RelatedID, Version: 3, Title: "Cannot rewrite completed task"}, owner("task-reopen")); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	drafts, err := s.Drafts(ctx, i.ID, 50, 0)
	if err != nil || drafts.Total != 1 || drafts.List[0].Text != "Version two" || drafts.List[0].Version != 2 {
		t.Fatal(drafts, err)
	}
	tasks, err := s.Tasks(ctx, i.ID, "done", 50, 0)
	if err != nil || tasks.Total != 1 || tasks.List[0].Version != 3 {
		t.Fatal(tasks, err)
	}
}
