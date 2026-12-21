package bulkmail

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

// The fixture has no delivery worker. Queue tests verify queue rows only.
func verifyManualCampaign(t *testing.T, ctx context.Context, db gdb.DB) {
	t.Helper()
	for _, statement := range []string{
		`INSERT INTO okwhip_sourcing_companies VALUES
 (40,'Manual contact','manual.invalid','candidate'),
 (41,'Excluded contact','excluded.invalid','excluded'),
 (42,'Domain suppressed company','stop.invalid','candidate'),
 (43,'Opted-out contact','opted-out.invalid','candidate')`,
		`INSERT INTO okwhip_sourcing_contacts VALUES
 (40,40,' Source@manual.invalid '),(41,41,'excluded@manual.invalid'),
 (42,42,'domain@manual.invalid'),(43,43,'opted@manual.invalid')`,
		`INSERT INTO bm_contacts VALUES (43,0)`,
		`INSERT INTO okwhip_sourcing_prospects VALUES (43,43,43)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, email := range []string{"Source@manual.invalid", "direct@manual.invalid", "excluded@manual.invalid", "domain@manual.invalid", "opted@manual.invalid", "archive@example.invalid"} {
		if _, err := RecordConsent(ctx, db, 9, ConsentInput{Email: email, Source: "recipient_reply", Reference: "synthetic opt-in", OccurredAt: time.Now().Add(-time.Minute).Unix(), Explicit: true}); err != nil {
			t.Fatal(err)
		}
	}

	initialTasks, err := db.GetCount(ctx, "SELECT COUNT(*) FROM email_tasks")
	if err != nil {
		t.Fatal(err)
	}
	initialReviews, err := db.GetCount(ctx, "SELECT COUNT(*) FROM okwhip_bulk_mail_reviews")
	if err != nil {
		t.Fatal(err)
	}
	addresses := "Source@manual.invalid； source@manual.invalid\ndirect@manual.invalid,blocked@sub.stop.invalid;quiet@example.invalid;uncertain@example.invalid;excluded@manual.invalid;domain@manual.invalid;opted@manual.invalid;archive@example.invalid;RSVP@fixture.invalid;legacy@smtp.invalid"
	preview, err := PreviewManual(ctx, db, addresses)
	want := []string{"eligible", "eligible", "suppressed", "missing_email_opt_in", "pending_or_unknown_send", "company_excluded", "suppressed", "contact_opted_out", "archived_duplicate", "email_opt_in_revoked", "pending_or_unknown_send"}
	if err != nil || preview.BatchID != 0 || len(preview.Rows) != len(want) {
		t.Fatalf("manual preview got %#v, %v", preview, err)
	}
	// The legacy recipient has a confirmed SMTP log but unresolved campaign
	// state. Still show the timestamp, never offer that combination as a repeat.
	if legacy := preview.Rows[10]; legacy.LastSentAt != 145 || AmandaReviewRecipient(legacy) {
		t.Fatal("mixed legacy history must remain visible but blocked")
	}
	for i, row := range preview.Rows {
		reason := row.Reason
		if row.Status == StatusEligible {
			reason = "eligible"
		}
		if reason != want[i] || len(row.CompanyIDs) != 0 {
			t.Fatalf("row %d got %#v, want %s", i, row, want[i])
		}
	}
	if n, err := db.GetCount(ctx, "SELECT COUNT(*) FROM okwhip_bulk_mail_reviews"); n != initialReviews || err != nil {
		t.Fatalf("preview created a review: %d, %v", n, err)
	}
	request := ManualReviewInput{Addresses: addresses, IdempotencyKey: "035c037e-d8ba-419c-9bed-00314fe44efb"}
	saved, err := SubmitManualReview(ctx, db, 9, request)
	if err != nil || saved.ID <= 0 || saved.BatchID != 0 || !reflect.DeepEqual(saved.Snapshot, preview) {
		t.Fatalf("saved manual review got %#v, %v", saved, err)
	}
	mine, err := ListDirectReviews(ctx, db, 9)
	if err != nil || len(mine.List) == 0 || mine.List[0].ID != saved.ID {
		t.Fatalf("manual review not found by its creator: %v, %v", mine, err)
	}
	for _, row := range mine.List {
		if row.BatchID != 0 || row.CreatedBy != 9 {
			t.Fatal("non-direct or foreign review in direct review list")
		}
	}
	other, err := ListDirectReviews(ctx, db, 91919)
	if err != nil || len(other.List) != 0 {
		t.Fatalf("cross-actor review listing: %v, %v", other, err)
	}
	if _, err := ListDirectReviews(ctx, db, 0); err == nil {
		t.Fatal("anonymous review listing")
	}
	request.Addresses = strings.Replace(request.Addresses, "；", ";", 1)
	if replay, err := SubmitManualReview(ctx, db, 9, request); err != nil || !reflect.DeepEqual(replay, saved) {
		t.Fatalf("manual review replay got %#v, %v", replay, err)
	}
	request.Addresses = "other@manual.invalid"
	if _, err := SubmitManualReview(ctx, db, 9, request); !errors.Is(err, ErrReviewConflict) {
		t.Fatalf("reused key with a changed manual selection got %v", err)
	}
	if reopened, err := GetReview(ctx, db, 9, saved.ID); err != nil || !reflect.DeepEqual(reopened, saved) {
		t.Fatalf("reopened manual review got %#v, %v", reopened, err)
	}
	if n, err := db.GetCount(ctx, "SELECT COUNT(*) FROM email_tasks"); n != initialTasks || err != nil {
		t.Fatalf("manual review submitted a task: %d, %v", n, err)
	}
	in := CampaignInput{ReviewID: saved.ID, TemplateID: 1, Sender: "sales@fixture.invalid",
		Subject: "Synthetic manual subject", PostalAddress: "100 Fictional Fixture Lane"}
	details, err := CampaignDetails(ctx, db, 9, in)
	if err != nil || !reflect.DeepEqual(details.Recipients, []string{"Source@manual.invalid", "direct@manual.invalid"}) {
		t.Fatalf("manual campaign details got %#v, %v", details, err)
	}
	confirm := CampaignConfirm{ReviewID: in.ReviewID, TemplateID: in.TemplateID, Subject: in.Subject,
		Sender: in.Sender, PostalAddress: in.PostalAddress, Fingerprint: details.Fingerprint, Confirmed: true}
	// Use the owner's exact review ID and valid fingerprint. Neither may
	// authorize another operator, even on the idempotent receipt path.
	checkPrivate := func(stage string) {
		t.Helper()
		const otherActor = 91919
		if got, err := GetReview(ctx, db, otherActor, saved.ID); !errors.Is(err, ErrReviewNotFound) || !reflect.DeepEqual(got, Review{}) {
			t.Fatalf("%s: foreign direct review exposed: %#v, %v", stage, got, err)
		}
		if got, err := CampaignDetails(ctx, db, otherActor, in); !errors.Is(err, ErrReviewNotFound) || !reflect.DeepEqual(got, CampaignPreview{}) {
			t.Fatalf("%s: foreign direct campaign preview exposed: %#v, %v", stage, got, err)
		}
		if got, err := QueueCampaign(ctx, db, otherActor, confirm); !errors.Is(err, ErrReviewNotFound) || got != (CampaignResult{}) {
			t.Fatalf("%s: foreign direct confirmation returned a task: %#v, %v", stage, got, err)
		}
	}
	checkPrivate("before queue")
	if got, err := GetReview(ctx, db, 0, saved.ID); err == nil || !reflect.DeepEqual(got, Review{}) {
		t.Fatalf("anonymous direct review returned data: %#v, %v", got, err)
	}
	if got, err := CampaignDetails(ctx, db, 0, in); err == nil || !reflect.DeepEqual(got, CampaignPreview{}) {
		t.Fatalf("anonymous direct campaign preview returned data: %#v, %v", got, err)
	}
	if got, err := QueueCampaign(ctx, db, 0, confirm); err == nil || got != (CampaignResult{}) {
		t.Fatalf("anonymous direct confirmation returned a task: %#v, %v", got, err)
	}
	if _, err := db.Exec(ctx, "UPDATE okwhip_sourcing_companies SET status='excluded' WHERE id=40"); err != nil {
		t.Fatal(err)
	}
	if _, err := QueueCampaign(ctx, db, 9, confirm); !errors.Is(err, ErrCampaignChanged) {
		t.Fatalf("manually entered excluded company was queued: %v", err)
	}
	if n, err := db.GetCount(ctx, "SELECT COUNT(*) FROM email_tasks"); n != initialTasks || err != nil {
		t.Fatalf("failed confirmation created a task: %d, %v", n, err)
	}
	if _, err := db.Exec(ctx, "UPDATE okwhip_sourcing_companies SET status='candidate' WHERE id=40"); err != nil {
		t.Fatal(err)
	}
	queued, err := QueueCampaign(ctx, db, 9, confirm)
	if err != nil || queued.TaskID <= 0 || queued.RecipientCount != 2 {
		t.Fatalf("manual queue got %#v, %v", queued, err)
	}
	checkPrivate("after queue")
	if replay, err := QueueCampaign(ctx, db, 9, confirm); err != nil || replay != queued {
		t.Fatalf("owner could not replay the direct receipt: %#v, %v", replay, err)
	}
	if n, err := db.GetCount(ctx, "SELECT COUNT(*) FROM email_tasks"); err != nil || n != initialTasks+1 {
		t.Fatalf("direct confirmations should create exactly one task, got %d, %v", n-initialTasks, err)
	}
	if n, err := db.GetCount(ctx, "SELECT COUNT(*) FROM recipient_info WHERE task_id=? AND is_sent=0", queued.TaskID); n != 2 || err != nil {
		t.Fatalf("queue should have 2 untouched recipients, got %d, %v", n, err)
	}
	if reopened, err := GetReview(ctx, db, 9, saved.ID); err != nil || reopened.Campaign == nil || *reopened.Campaign != queued {
		t.Fatalf("reopened manual review lacks queue receipt: %#v, %v", reopened, err)
	}
}
