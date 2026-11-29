package whatsapp

import (
	"billionmail-core/internal/service/okwhip/suppression"
	"context"
	"errors"
	"testing"
	"time"
)

func TestPostgresConsentIsIndependentAndOptOutCannotBeUndone(t *testing.T) {
	s, _, company := fixture(t)
	ctx := context.Background()
	i := identity(t, s, company.Company.ID)
	if _, err := suppression.NewStore(s.DB).Add(ctx, suppression.Input{Kind: "email", Value: "noemail@synthetic.example.invalid", Reason: "Synthetic email optout", Source: "test"}, suppression.Actor{ID: 1, IdempotencyKey: "email-optout-only"}); err != nil {
		t.Fatal(err)
	}
	fresh, err := s.Get(ctx, i.ID)
	if err != nil || fresh.Identity.ConsentStatus != "unknown" || !fresh.Identity.DraftAllowed {
		t.Fatal("email state impersonated WhatsApp state", err)
	}
	consent := ConsentInput{Status: "opted_in", Source: "Agent cannot declare owner permission", At: time.Now().Unix()}
	if _, err := s.SetConsent(ctx, i.ID, i.Version, consent, agent("agent-cannot-optin")); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	consent.Status = "opted_out"
	consent.Source = "Agent records synthetic optout receipt"
	out, err := s.SetConsent(ctx, i.ID, i.Version, consent, agent("agent-optout"))
	if err != nil || out.Identity.DraftAllowed {
		t.Fatal(out, err)
	}
	consent.Status = "opted_in"
	if _, err := s.SetConsent(ctx, i.ID, out.Identity.Version, consent, owner("owner-no-unblock")); !errors.Is(err, ErrForbidden) {
		t.Fatal("optout cleared without separate owner workflow", err)
	}
	if _, err := s.SaveDraft(ctx, i.ID, out.Identity.Version, DraftInput{Kind: "text", Text: "Do not prepare outbound after optout"}, owner("out-no-draft")); !errors.Is(err, ErrBlocked) {
		t.Fatal(err)
	}
	if _, err := s.AddNote(ctx, i.ID, out.Identity.Version, NoteInput{Direction: "outbound", Text: "Historical manual note, not a send request"}, owner("out-history-note")); err != nil {
		t.Fatal("history cannot be maintained", err)
	}
	if count(t, s.DB, "okwhip_suppressions") != 1 {
		t.Fatal("WhatsApp optout modified email suppression")
	}
}

func TestPostgresBlockPreservesFirstReasonAndAllowsHistoricalWork(t *testing.T) {
	s, _, company := fixture(t)
	ctx := context.Background()
	i := identity(t, s, company.Company.ID)
	blocked, err := s.Block(ctx, i.ID, i.Version, "Synthetic request to stop", agent("block-inbound"))
	if err != nil || blocked.Identity.DraftBlockReason != "whatsapp_blocked" {
		t.Fatal(blocked, err)
	}
	repeat, err := s.Block(ctx, i.ID, blocked.Identity.Version, "Do not overwrite first reason", agent("block-again"))
	if err != nil || repeat.Identity.BlockReason != "Synthetic request to stop" || repeat.Identity.Version != blocked.Identity.Version {
		t.Fatal(repeat, err)
	}
	if _, err := s.SaveDraft(ctx, i.ID, blocked.Identity.Version, DraftInput{Kind: "text", Text: "Blocked"}, owner("blocked-draft")); !errors.Is(err, ErrBlocked) {
		t.Fatal(err)
	}
	if _, err := s.SaveTask(ctx, i.ID, blocked.Identity.Version, TaskInput{Title: "Check optout handling"}, owner("blocked-task")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetConsent(ctx, i.ID, blocked.Identity.Version+1, ConsentInput{Status: "opted_in", Source: "No unblock route", At: time.Now().Unix()}, owner("blocked-optin")); !errors.Is(err, ErrBlocked) {
		t.Fatal(err)
	}
}

func TestPostgresCurrentCompanyPolicyStopsDraftPreparation(t *testing.T) {
	s, data, company := fixture(t)
	ctx := context.Background()
	i := identity(t, s, company.Company.ID)
	if _, err := suppression.NewStore(s.DB).Add(ctx, suppression.Input{Kind: "domain", Value: company.Company.Domain, Reason: "Synthetic global do-not-contact", Source: "test"}, suppression.Actor{ID: 1, IdempotencyKey: "company-global-block"}); err != nil {
		t.Fatal(err)
	}
	detail, err := s.Get(ctx, i.ID)
	if err != nil || !detail.Company.DomainSuppressed || detail.Identity.DraftBlockReason != "company_domain_suppressed" {
		t.Fatal(detail, err)
	}
	blocked, err := s.List(ctx, ListInput{BlockedOnly: true, Limit: 50})
	if err != nil || blocked.Total != 1 || len(blocked.List) != 1 {
		t.Fatal("global company block omitted from blocked filter", blocked, err)
	}
	if _, err := s.SaveDraft(ctx, i.ID, i.Version, DraftInput{Kind: "text", Text: "Global company block"}, owner("global-block-draft")); !errors.Is(err, ErrBlocked) {
		t.Fatal(err)
	}
	if _, err := data.ExcludeCompany(ctx, company.Company.ID, company.Company.Version, "Synthetic company exclusion", owner("exclude-company")); err != nil {
		t.Fatal(err)
	}
	detail, err = s.Get(ctx, i.ID)
	if err != nil || detail.Identity.DraftBlockReason != "company_excluded" {
		t.Fatal(detail, err)
	}
	if _, err := s.AddNote(ctx, i.ID, i.Version, NoteInput{Direction: "note", Text: "Keep historical context despite company exclusion"}, owner("excluded-history")); err != nil {
		t.Fatal(err)
	}
}
