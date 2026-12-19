package bulkmail

import (
	"context"
	"errors"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/unsubscribe"

	"github.com/gogf/gf/v2/database/gdb"
)

func verifyConsentEvidence(t *testing.T, ctx context.Context, db gdb.DB) {
	t.Helper()
	email := "quiet@example.invalid"
	occurredAt := time.Now().Unix() - 60
	grant := ConsentInput{Email: "Quiet@Example.invalid", Explicit: true, Source: "confirmed_form", Reference: "record-form-12", OccurredAt: occurredAt}
	checkPreview := func(companyID int64, status, reason string) {
		t.Helper()
		result, err := Preview(ctx, db, PreviewInput{BatchID: 1, CompanyIDs: []int64{companyID}})
		if err != nil || len(result.Rows) != 1 || result.Rows[0].Status != status || result.Rows[0].Reason != reason {
			t.Fatalf("unexpected consent assessment: %#v, %v", result, err)
		}
	}
	if state, err := GetConsent(ctx, db, grant.Email); err != nil || state.State != ConsentStateNone || state.Email != email {
		t.Fatalf("missing consent became permission: %#v, %v", state, err)
	}
	for _, invalid := range []ConsentInput{
		{Email: grant.Email, Source: grant.Source, Reference: grant.Reference, OccurredAt: grant.OccurredAt},
		{Email: grant.Email, Explicit: true, Source: "imported_list", Reference: grant.Reference, OccurredAt: grant.OccurredAt},
		{Email: grant.Email, Explicit: true, Source: grant.Source, Reference: " ", OccurredAt: grant.OccurredAt},
		{Email: grant.Email, Explicit: true, Source: grant.Source, Reference: grant.Reference, OccurredAt: time.Now().Unix() + 60},
	} {
		if _, err := RecordConsent(ctx, db, 9, invalid); !errors.Is(err, ErrConsentInvalid) {
			t.Fatalf("invalid consent evidence accepted: %v", err)
		}
	}
	if state, err := RecordConsent(ctx, db, 9, grant); err != nil || !state.Granted() || state.Email != email || state.RecordedBy != 9 {
		t.Fatalf("explicit consent record: %#v, %v", state, err)
	}
	checkPreview(4, StatusEligible, "opt_in_without_matching_send")
	if state, err := RevokeConsent(ctx, db, 9, ConsentRevokeInput{Email: email, Reference: "recipient-withdrawal-12", OccurredAt: occurredAt}); err != nil || state.State != ConsentStateRevoked {
		t.Fatalf("same-second withdrawal did not win: %#v, %v", state, err)
	}
	checkPreview(4, StatusBlocked, "email_opt_in_revoked")
	if state, err := RecordConsent(ctx, db, 9, grant); err != nil || state.State != ConsentStateRevoked {
		t.Fatalf("old grant replay re-enabled consent: %#v, %v", state, err)
	}
	grant.Reference = "different-without-new-time"
	if _, err := RecordConsent(ctx, db, 9, grant); !errors.Is(err, ErrConsentConflict) {
		t.Fatalf("same-time conflict accepted: %v", err)
	}
	grant.OccurredAt++
	grant.Reference = "fresh-recipient-opt-in-13"
	if state, err := RecordConsent(ctx, db, 9, grant); err != nil || !state.Granted() {
		t.Fatalf("fresh explicit permission failed: %#v, %v", state, err)
	}
	checkPreview(4, StatusEligible, "opt_in_without_matching_send")

	for _, statement := range unsubscribe.SchemaStatements() {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	// Exercise U2's public audit when the address already had a manual
	// suppression. The audit is authoritative independently of the original
	// suppression reason. Use an owner-style explicit removal afterwards.
	store := suppression.NewStore(db)
	entry, err := store.Add(ctx, suppression.Input{Kind: "email", Value: email, Reason: "temporary hold", Source: "manual"},
		suppression.Actor{ID: 9, IdempotencyKey: "consent-opt-out-fixture-add"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := unsubscribe.New(db).Manual(ctx, email, "192.0.2.1:1234", nil); err != nil {
		t.Fatal(err)
	}
	grant.Reference = "another-assertion-while-blocked"
	grant.OccurredAt++
	if _, err := RecordConsent(ctx, db, 9, grant); !errors.Is(err, ErrConsentSuppressed) {
		t.Fatalf("actively suppressed address accepted new grant: %v", err)
	}
	checkPreview(4, StatusBlocked, "suppressed")
	if _, err := store.Remove(ctx, entry.ID, true, suppression.Actor{ID: 9, IdempotencyKey: "consent-opt-out-fixture-remove"}); err != nil {
		t.Fatal(err)
	}
	checkPreview(4, StatusBlocked, "email_opt_in_revoked")
	if state, err := GetConsent(ctx, db, email); err != nil || state.State != ConsentStateRevoked || state.Source != "system_unsubscribe" {
		t.Fatalf("public withdrawal lost after clearing suppression: %#v, %v", state, err)
	}
}
