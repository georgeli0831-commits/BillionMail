package sourcingai

import (
	"billionmail-core/internal/service/okwhip/channelcontact"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingweb"
	"context"
	"strings"
	"testing"
	"time"
)

func focusedFixture(t *testing.T) *aiFixture {
	t.Helper()
	t.Setenv("BILLIONMAIL_OKWHIP_W1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_W2_ENABLED", "true")
	return newAIFixture(t)
}

func seedFocusedIdentityEvidence(t *testing.T, f *aiFixture) {
	t.Helper()
	for field, value := range map[string]string{"company_type": "bakery", "entity_role": "buyer", "products": "whipped cream"} {
		updated, err := sourcing.NewStore(f.db).AddEvidence(context.Background(), f.company.Company.ID, f.company.Company.Version, sourcing.EvidenceInput{Field: field, Value: value, Kind: "web_page", Label: "fact", SourceURL: "https://example.com/", Excerpt: value, RetrievedAt: time.Now().Unix()}, f.actor("focused-existing-"+field))
		if err != nil {
			t.Fatal(err)
		}
		f.company = updated
	}
	updated, err := sourcing.NewStore(f.db).AddContact(context.Background(), f.company.Company.ID, f.company.Company.Version, sourcing.ContactInput{Email: "sales@example.com", EmailSourceURL: "https://example.com/", EmailSourceKind: "company_site", VerificationStatus: "none"}, f.actor("focused-existing-email"))
	if err != nil {
		t.Fatal(err)
	}
	f.company = updated
}

func TestFocusedPGResearchContinuesPastEmailAndOnlyAddsContactEvidence(t *testing.T) {
	f := focusedFixture(t)
	seedFocusedIdentityEvidence(t, f)
	f.store.fetch = func(ctx context.Context, url string, before func(context.Context) error) (sourcingweb.Page, error) {
		f.fetchCalls.Add(1)
		if err := before(ctx); err != nil {
			return sourcingweb.Page{}, err
		}
		return sourcingweb.Page{SourceURL: "https://example.com/", RetrievedAt: time.Now().Unix(), ContentHash: "synthetic-wa-page", Text: "Phone +1 (202) 555-0100. WhatsApp https://wa.me/12025550100?text=Hello"}, nil
	}
	f.store.modelCall = func(ctx context.Context, model modelConfig, request modelRequest) (modelResponse, error) {
		f.modelCalls.Add(1)
		if !strings.Contains(request.Messages[0].Content, "whatsapp_url") {
			t.Error("worker used legacy email prompt")
		}
		return modelResponse{Input: 100, Output: 100, Total: 200, Content: outputJSON(
			modelFinding{Field: "phone", Value: "+1 (202) 555-0100", Label: "fact", Quote: "Phone +1 (202) 555-0100.", SourceURL: "https://example.com/"},
			modelFinding{Field: "whatsapp_url", Value: "https://wa.me/12025550100?text=Hello", Label: "fact", Quote: "WhatsApp https://wa.me/12025550100?text=Hello", SourceURL: "https://example.com/"})}, nil
	}
	legacy, err := f.store.Start(context.Background(), f.input("research"), f.p, f.actor("focused-legacy-complete"))
	if err != nil {
		t.Fatal(err)
	}
	f.startRuntime(t)
	legacyDone := f.wait(t, legacy.ID, "success", "partial", "failed", "cancelled", "interrupted")
	if legacyDone.Status != "success" {
		t.Fatalf("legacy job ended status=%s code=%s", legacyDone.Status, legacyDone.ErrorCode)
	}
	legacyResult, err := f.store.Result(context.Background(), legacy.ID, f.p)
	if err != nil || len(legacyResult.Companies) != 1 || legacyResult.Companies[0].Status != "already_complete" || f.modelCalls.Load() != 0 {
		t.Fatal("legacy email-complete behavior changed", err)
	}
	f.exec(t, `INSERT INTO okwhip_suppressions(kind,value,reason,source,created_at,updated_at,created_by) VALUES ('email','sales@example.com','Synthetic email-only optout','synthetic',?,?, 'synthetic-owner')`, time.Now().Unix(), time.Now().Unix())
	input := f.input("research")
	input.TargetChannel = targetWhatsApp
	run, err := f.store.Start(context.Background(), input, f.p, f.actor("focused-research-start"))
	if err != nil || run.TargetChannel != targetWhatsApp {
		t.Fatal(err)
	}
	focusedDone := f.wait(t, run.ID, "success", "partial", "failed", "cancelled", "interrupted")
	if focusedDone.Status != "success" {
		t.Fatalf("focused job ended status=%s code=%s", focusedDone.Status, focusedDone.ErrorCode)
	}
	result, err := f.store.Result(context.Background(), run.ID, f.p)
	if err != nil || len(result.Companies) != 1 || len(result.Companies[0].Findings) != 2 || f.modelCalls.Load() != 1 || f.fetchCalls.Load() != 1 {
		t.Fatal("focused task stopped at email or re-fetched after contacts complete", err)
	}
	detail, err := sourcing.NewStore(f.db).GetCompany(context.Background(), f.company.Company.ID)
	if err != nil {
		t.Fatal(err)
	}
	contacts := channelcontact.Extract(detail)
	if len(contacts.Contacts) != 2 {
		t.Fatal("focused contacts unavailable as source evidence", contacts)
	}
	for _, contact := range contacts.Contacts {
		if contact.PlatformVerified || contact.ConsentStatus != channelcontact.ConsentUnknown || contact.SourceStatus != channelcontact.SourceUnverified || len(contact.Provenance) != 1 {
			t.Fatal("focused output granted account verification or consent")
		}
	}
	if f.count(t, `SELECT COUNT(*) FROM okwhip_sourcing_contacts`) != 1 || f.count(t, `SELECT COUNT(*) FROM bm_contacts`) != 0 {
		t.Fatal("focused research wrote contacts outside evidence")
	}
	row, err := f.db.GetOne(context.Background(), `SELECT to_regclass('okwhip_whatsapp_identities') AS identities`)
	if err != nil || row["identities"].String() != "" {
		t.Fatal("focused research created channel identities")
	}
}

func TestFocusedPGConcurrentSnapshotsMustRejectLaterStaleJob(t *testing.T) {
	f := focusedFixture(t)
	ctx := context.Background()
	firstInput := f.input("research")
	firstInput.TargetChannel = targetWhatsApp
	firstInput.URLs = []CompanyURLs{{CompanyID: f.company.Company.ID, URLs: []string{"https://example.com/"}}}
	first, err := f.store.Start(ctx, firstInput, f.p, f.actor("focused-order-first"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.store.Start(ctx, f.input("research"), f.p, f.actor("focused-order-second"))
	if err != nil {
		t.Fatal(err)
	}
	// Reproduce the old fixture's alternate random-ID order without relying on
	// timing: both queued snapshots refer to company version 1; the first writes.
	f.exec(t, `UPDATE okwhip_sourcing_ai_runs SET created_at=1 WHERE id=?`, first.ID)
	f.exec(t, `UPDATE okwhip_sourcing_ai_runs SET created_at=2 WHERE id=?`, second.ID)
	f.startRuntime(t)
	firstDone := f.wait(t, first.ID, "success", "partial", "failed")
	if firstDone.Status != "success" {
		t.Fatalf("controlled first job status=%s code=%s", firstDone.Status, firstDone.ErrorCode)
	}
	stale := f.wait(t, second.ID, "partial", "failed", "success")
	if stale.ErrorCode != "VERSION_CONFLICT" || f.modelCalls.Load() != 1 || f.fetchCalls.Load() != 1 {
		t.Fatal("stale second snapshot overwrote first or caused extra external calls", stale.Status, stale.ErrorCode)
	}
}
