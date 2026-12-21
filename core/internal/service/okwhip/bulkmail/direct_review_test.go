package bulkmail

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func amandaTestRow(delivery string, subscribed bool) PreviewRow {
	return PreviewRow{
		DeliveryAddress: delivery,
		Assessment:      Assess(Input{Email: delivery, HasEmailOptIn: subscribed}),
	}
}

func TestAmandaReviewRecipientRequiresExactAssessment(t *testing.T) {
	row := amandaTestRow("Buyer@trade.invalid", false)
	if row.Status != StatusReview || row.Reason != "missing_email_opt_in" || !AmandaReviewRecipient(row) {
		t.Fatal("missing consent alone must remain reviewable by the Amanda owner without granting consent")
	}
	if !AmandaReviewRecipient(amandaTestRow(row.DeliveryAddress, true)) {
		t.Fatal("subscribed buyer cannot be selected")
	}
	for _, mutate := range []func(*PreviewRow){
		func(r *PreviewRow) { r.Status = StatusBlocked },
		func(r *PreviewRow) { r.Status = StatusAlreadySent },
		func(r *PreviewRow) { r.Status = StatusInvalid },
		func(r *PreviewRow) { r.Status = StatusEligible },
		func(r *PreviewRow) { r.Reason = "pending_or_unknown_send" },
		func(r *PreviewRow) { r.Reason = "email_opt_in_revoked" },
		func(r *PreviewRow) { r.Reason = "unexpected" },
		func(r *PreviewRow) { r.LastSentAt = 123 },
		func(r *PreviewRow) { r.HistorySource = "outreach" },
		func(r *PreviewRow) { r.CompanyIDs = []int64{1} },
	} {
		bad := row
		mutate(&bad)
		if AmandaReviewRecipient(bad) {
			t.Errorf("accepted inconsistent, blocked or unknown assessment: %+v", bad)
		}
	}
}

func TestAmandaSelectionPreservesOrderAndCasingAcrossSnapshots(t *testing.T) {
	var review Review
	var selected, keys []string
	for i := 0; i < MaxAmandaRecipients; i++ {
		address := fmt.Sprintf("Buyer%04d@trade.invalid", i)
		review.Snapshot.Rows = append(review.Snapshot.Rows, amandaTestRow(address, i%2 == 0))
		selected = append(selected, address)
		keys = append(keys, strings.ToLower(address))
	}
	slices.Reverse(selected)
	slices.Reverse(keys)
	got, err := amandaSelection(review, selected)
	if err != nil || !slices.Equal(got, keys) {
		t.Fatalf("large mixed selection failed: %v", err)
	}
	if got, err = amandaSelection(review, selected[49:52]); err != nil || !slices.Equal(got, keys[49:52]) {
		t.Fatal("subset crossing a review boundary did not preserve order")
	}
	for _, invalid := range [][]string{
		nil, {""}, {keys[0]}, {selected[0], selected[0]}, {selected[0], "other@trade.invalid"},
	} {
		if _, err = amandaSelection(review, invalid); err == nil {
			t.Fatal("accepted an empty, repeated, altered or unknown selection")
		}
	}
	review.Snapshot.Rows = append(review.Snapshot.Rows, amandaTestRow("extra@trade.invalid", false))
	if _, err = amandaSelection(review, selected); err == nil {
		t.Fatal("oversize snapshot")
	}
}

func TestAmandaSelectionRejectsAmbiguousOrIneligibleRecipient(t *testing.T) {
	a := amandaTestRow("Buyer@trade.invalid", false)
	b := amandaTestRow("other@trade.invalid", false)
	b.Status, b.Reason = StatusBlocked, "suppressed"
	review := Review{Snapshot: PreviewResult{Rows: []PreviewRow{a, b}}}
	selection := []string{a.DeliveryAddress}
	if _, err := amandaSelection(review, selection); err != nil {
		t.Fatalf("an unselected row should not prevent a valid subset: %v", err)
	}
	if _, err := amandaSelection(review, []string{b.DeliveryAddress}); err == nil {
		t.Fatal("selected a blocked address")
	}
	for _, mutate := range []func(*Review){
		func(r *Review) { r.BatchID = 1 },
		func(r *Review) { r.Snapshot.BatchID = 1 },
		func(r *Review) { r.Campaign = &CampaignResult{} },
		func(r *Review) { r.Snapshot.Rows[1] = amandaTestRow(a.Email, true) },
		func(r *Review) { r.Snapshot.Rows[1].Email = a.Email },
	} {
		bad := review
		bad.Snapshot.Rows = slices.Clone(review.Snapshot.Rows)
		mutate(&bad)
		if _, err := amandaSelection(bad, selection); err == nil {
			t.Fatal("accepted a sourcing, queued or ambiguous snapshot")
		}
	}
}

func TestAmandaRepeatRequiresKnownAcceptedEvidence(t *testing.T) {
	row := amandaTestRow("Buyer@trade.invalid", false)
	row.Status, row.Reason, row.LastSentAt = StatusAlreadySent, "positive_send_evidence", 123
	for _, source := range []string{"outreach", historyAPIMail, historyCampaignSMTP, historyCampaignHTTPS} {
		row.HistorySource = source
		if !AmandaReviewRecipient(row) {
			t.Fatal("confirmed prior delivery was excluded", source)
		}
	}
	for _, change := range []func(*PreviewRow){
		func(row *PreviewRow) { row.HistorySource = "" },
		func(row *PreviewRow) { row.HistorySource = "invalid" },
		func(row *PreviewRow) { row.LastSentAt = 0 },
		func(row *PreviewRow) { row.LastSentAt = -1 },
		func(row *PreviewRow) { row.Reason = "pending_or_unknown_send" },
		func(row *PreviewRow) { row.Status = StatusBlocked },
		func(row *PreviewRow) { row.CompanyIDs = []int64{7} },
	} {
		r := row
		change(&r)
		if AmandaReviewRecipient(r) {
			t.Fatal("unsafe prior evidence", r)
		}
	}
}
