package whatsapp

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"errors"
	"testing"
	"time"
)

func TestPostgresManualTimelineDraftsTasksAndConsent(t *testing.T) {
	s, _, company := fixture(t)
	ctx := context.Background()
	i := identity(t, s, company.Company.ID)
	if i.ConsentStatus != "unknown" || i.Phone != "" || !i.DraftAllowed {
		t.Fatal("new identity inherited channel permission")
	}
	note, err := s.AddNote(ctx, i.ID, i.Version, NoteInput{Direction: "inbound", Text: "Synthetic manually registered historical message", OccurredAt: 0}, owner("note-manual"))
	if err != nil || note.Identity.Version != 2 {
		t.Fatal(note, err)
	}
	draft, err := s.SaveDraft(ctx, i.ID, note.Identity.Version, DraftInput{Kind: "text", Text: "Synthetic draft only", Language: "en"}, agent("draft-create"))
	if err != nil || draft.RelatedID <= 0 {
		t.Fatal(draft, err)
	}
	task, err := s.SaveTask(ctx, i.ID, draft.Identity.Version, TaskInput{Title: "Review customer needs", DueAt: time.Now().Add(time.Hour).Unix()}, agent("task-create"))
	if err != nil {
		t.Fatal(err)
	}
	taskDone, err := s.CompleteTask(ctx, i.ID, task.Identity.Version, task.RelatedID, 1, agent("task-complete"))
	if err != nil {
		t.Fatal(err)
	}
	consent, err := s.SetConsent(ctx, i.ID, taskDone.Identity.Version, ConsentInput{Status: "opted_in", Source: "Owner records a synthetic explicit permission receipt", At: time.Now().Unix()}, owner("consent-in"))
	if err != nil || consent.Identity.ConsentDeclaredBy != "ui:synthetic-owner" {
		t.Fatal(consent, err)
	}
	detail, err := s.Get(ctx, i.ID)
	if err != nil || detail.Identity.Version != 6 || detail.Company.ID != company.Company.ID || detail.Timeline.Total != 6 || detail.Drafts.Total != 1 || detail.Tasks.Total != 1 || detail.Tasks.List[0].Status != "done" {
		t.Fatal(detail, err)
	}
	for _, event := range detail.Timeline.List {
		if event.Source != "manual" {
			t.Fatal("manual event masqueraded as provider receipt")
		}
	}
	if detail.Drafts.List[0].Status != "draft" || detail.Drafts.List[0].Source != "manual" || Metadata().CanSend {
		t.Fatal("preparation masqueraded as delivery")
	}
	image, err := s.SaveDraft(ctx, i.ID, consent.Identity.Version, DraftInput{Kind: "image_caption", ImageURL: "https://synthetic.example.invalid/image.png", Caption: "Synthetic media reference", Language: "zh-CN"}, owner("draft-image"))
	if err != nil || image.Identity.Version != 7 {
		t.Fatal(image, err)
	}
	if count(t, s.DB, "bm_contacts") != 0 || count(t, s.DB, "okwhip_sourcing_prospects") != 0 {
		t.Fatal("WhatsApp prep activated email contacts/prospects")
	}
}

func TestPostgresAccountScopedReferencesAndProfileOwnership(t *testing.T) {
	s, data, company := fixture(t)
	ctx := context.Background()
	i := identity(t, s, company.Company.ID)
	if _, err := s.CreateIdentity(ctx, input(company.Company.ID), owner("duplicate-reference")); !errors.Is(err, ErrConflict) {
		t.Fatal("duplicate account/user accepted", err)
	}
	otherAccount := input(company.Company.ID)
	otherAccount.AccountRef = "second-account"
	if _, err := s.CreateIdentity(ctx, otherAccount, owner("different-account")); err != nil {
		t.Fatal("user reference incorrectly global", err)
	}
	phone := input(company.Company.ID)
	phone.UserID = "phone-user"
	phone.Phone = "+15551234567"
	if _, err := s.CreateIdentity(ctx, phone, owner("phone-reference")); err != nil {
		t.Fatal(err)
	}
	phone.UserID = "second-phone-user"
	if _, err := s.CreateIdentity(ctx, phone, owner("duplicate-account-phone")); !errors.Is(err, ErrConflict) {
		t.Fatal("duplicate phone in same account accepted", err)
	}
	other, err := data.CreateCompany(ctx, company.Company.StrategyID, company.Company.StrategyVersion, sourcing.CompanyInput{Name: "Synthetic other company", EntityRole: "buyer", CompanyType: "bakery"}, owner("company-other"))
	if err != nil {
		t.Fatal(err)
	}
	consent, err := s.SetConsent(ctx, i.ID, i.Version, ConsentInput{Status: "opted_in", Source: "Synthetic explicit permission", At: time.Now().Unix()}, owner("consent-profile"))
	if err != nil {
		t.Fatal(err)
	}
	profile := ProfileInput{CompanyID: other.Company.ID, DisplayName: "Corrected company association"}
	if _, err := s.UpdateIdentity(ctx, i.ID, consent.Identity.Version, profile, agent("agent-change-company")); !errors.Is(err, ErrForbidden) {
		t.Fatal("agent reassociated identity", err)
	}
	updated, err := s.UpdateIdentity(ctx, i.ID, consent.Identity.Version, profile, owner("owner-change-company"))
	if err != nil || updated.Identity.AccountRef != i.AccountRef || updated.Identity.UserID != i.UserID || updated.Identity.ConsentStatus != "unknown" {
		t.Fatal("reassociation carried old consent", updated, err)
	}
	missing := input(99999)
	missing.UserID = "missing-company"
	if _, err := s.CreateIdentity(ctx, missing, owner("missing-company")); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestPostgresChildRecordsStayInTheirConversation(t *testing.T) {
	s, _, company := fixture(t)
	ctx := context.Background()
	first := identity(t, s, company.Company.ID)
	other := input(company.Company.ID)
	other.UserID = "other-person"
	second, err := s.CreateIdentity(ctx, other, owner("other-identity"))
	if err != nil {
		t.Fatal(err)
	}
	draft, err := s.SaveDraft(ctx, second.Identity.ID, second.Identity.Version, DraftInput{Kind: "text", Text: "Synthetic second person's draft"}, owner("other-draft"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveDraft(ctx, first.ID, first.Version, DraftInput{ID: draft.RelatedID, Version: 1, Kind: "text", Text: "Cross-conversation overwrite"}, owner("foreign-draft")); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign draft editable", err)
	}
	task, err := s.SaveTask(ctx, second.Identity.ID, draft.Identity.Version, TaskInput{Title: "Second person's followup"}, owner("other-task"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompleteTask(ctx, first.ID, first.Version, task.RelatedID, 1, owner("foreign-task")); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign task completable", err)
	}
	if _, err := s.SaveTask(ctx, first.ID, first.Version, TaskInput{ID: task.RelatedID, Version: 1, Title: "Cross-person rewrite"}, owner("foreign-task-update")); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}
