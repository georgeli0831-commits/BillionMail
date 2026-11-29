package whatsapp

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPostgresManualInboundNeverOpensOfficialWindowOrMarketingDraft(t *testing.T) {
	s, _, company := fixture(t)
	ctx := context.Background()
	created, err := s.CreateIdentity(ctx, input(company.Company.ID), owner("window-identity"))
	if err != nil {
		t.Fatal(err)
	}
	claimed := time.Now().Add(-time.Hour).Unix()
	_, err = s.AddNote(ctx, created.Identity.ID, 1, NoteInput{Direction: "inbound", Text: "Synthetic manual inbound record", OccurredAt: claimed}, owner("window-manual-inbound"))
	if err != nil {
		t.Fatal(err)
	}
	detail, err := s.Get(ctx, created.Identity.ID)
	if err != nil || detail.Identity.OfficialWindowStatus != "unknown" || detail.Identity.LastOfficialInboundAt != 0 || detail.Identity.OfficialWindowExpiresAt != 0 {
		t.Fatal("manual note implied verified provider window", detail.Identity, err)
	}
	event := detail.Timeline.List[0]
	if event.Source != "manual" || event.OccurredAt != claimed || event.CreatedAt < claimed || event.Direction != "inbound" || detail.Identity.ConsentStatus != "unknown" {
		t.Fatal("claimed manual occurrence confused with verified receipt/consent", event)
	}
	row, err := s.DB.GetOne(ctx, `SELECT official_window_status,last_official_inbound_at,official_window_expires_at FROM okwhip_whatsapp_identities WHERE id=?`, created.Identity.ID)
	if err != nil || row["official_window_status"].String() != "unknown" || row["last_official_inbound_at"].Int64() != 0 || row["official_window_expires_at"].Int64() != 0 {
		t.Fatal("manual write changed reserved provider fields", err)
	}
	if _, err := s.SaveDraft(ctx, created.Identity.ID, 2, DraftInput{Kind: "text", Purpose: "marketing", Text: "Synthetic marketing draft"}, owner("window-no-marketing")); !errors.Is(err, ErrInvalid) {
		t.Fatal("marketing purpose accepted", err)
	}
	if _, err := s.SaveDraft(ctx, created.Identity.ID, 2, DraftInput{Kind: "text", Text: "Synthetic service response draft"}, owner("window-service-draft")); err != nil {
		t.Fatal(err)
	}
	drafts, err := s.Drafts(ctx, created.Identity.ID, 50, 0)
	if err != nil || drafts.Total != 1 || drafts.List[0].Purpose != "service" {
		t.Fatal("default draft not explicitly service purpose", drafts, err)
	}
}
