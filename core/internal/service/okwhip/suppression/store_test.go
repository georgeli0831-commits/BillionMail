package suppression

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func TestU1StoreMatchingAndAuditedCRUD(t *testing.T) {
	store := u1Fixture(t)
	ctx := context.Background()
	first := u1Add(t, store, "email", "  Sales@Example.Invalid  ", "email-add-one")
	duplicate, err := store.Add(ctx, Input{Kind: "email", Value: "sales@example.invalid", Reason: "replacement", Source: "import"}, Actor{ID: 1, IdempotencyKey: "email-add-two"})
	if err != nil || !reflect.DeepEqual(first, duplicate) || u1Count(t, store.DB, "okwhip_suppressions") != 1 || u1Count(t, store.DB, "okwhip_suppression_audit") != 2 {
		t.Fatalf("duplicate replaced first entry or lacked audit: %+v %v", duplicate, err)
	}
	if again := u1Add(t, store, "email", "  Sales@Example.Invalid  ", "email-add-one"); !reflect.DeepEqual(first, again) || u1Count(t, store.DB, "okwhip_suppression_audit") != 2 {
		t.Fatal("idempotent retry created audit/mutation")
	}
	if _, err = store.Add(ctx, Input{Kind: "email", Value: "other@example.invalid", Reason: "manual", Source: "admin"}, Actor{ID: 1, IdempotencyKey: "email-add-one"}); err == nil {
		t.Fatal("reused write key accepted different input")
	}
	u1Add(t, store, "domain", "BÜCHER.Example", "domain-add-one")
	for _, recipient := range []string{"SALES@example.INVALID", " Chef@Shop.BÜCHER.Example ", "chef@xn--bcher-kva.example"} {
		var refusal *ErrSuppressed
		err = Check(ctx, store.DB, recipient)
		if !errors.As(err, &refusal) || refusal.Recipient != recipient {
			t.Fatalf("suppression missed/original changed %q: %v", recipient, err)
		}
	}
	for _, recipient := range []string{"other@example.invalid", "chef@notxn--bcher-kva.example", "chef@xn--bcher-kva.example.invalid"} {
		if err = Check(ctx, store.DB, recipient); err != nil {
			t.Fatalf("dot boundary overmatched %q: %v", recipient, err)
		}
	}
	page, err := store.List(ctx, "BÜCHER.Example", 50, 0)
	if err != nil || page.Total != 1 || len(page.List) != 1 {
		t.Fatalf("IDN search failed: %+v %v", page, err)
	}
	if _, err = store.Remove(ctx, first.ID, false, Actor{ID: 1, IdempotencyKey: "remove-one"}); err == nil {
		t.Fatal("unconfirmed removal allowed")
	}
	removed, err := store.Remove(ctx, first.ID, true, Actor{ID: 1, IdempotencyKey: "remove-one"})
	if err != nil || !removed.Removed || len(removed.Entries) != 1 || removed.Entries[0] != first {
		t.Fatalf("audited remove failed: %+v %v", removed, err)
	}
	if err = Check(ctx, store.DB, "sales@example.invalid"); err != nil {
		t.Fatal("removed email stayed blocked", err)
	}
}

func TestU1LookupErrorsAreRetryableAndGuardIsAtomic(t *testing.T) {
	store := u1Fixture(t)
	u1Add(t, store, "email", "blocked@example.invalid", "lookup-blocked")
	ctx := context.Background()
	var lookup *LookupError
	err := store.DB.Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		blocked, err := GuardTx(ctx, tx, []string{"blocked@example.invalid", "allowed@example.invalid", "invalid"})
		if blocked != nil || !IsRecipientError(err) || errors.As(err, &lookup) {
			t.Fatalf("partial guard result on failure: %+v %v", blocked, err)
		}
		return err
	})
	if !IsRecipientError(err) || errors.As(err, &lookup) || IsSuppressed(err) {
		t.Fatal("invalid recipient was not a distinct permanent failure", err)
	}
	u1Exec(t, store.DB, `DROP TABLE okwhip_suppressions`)
	if err = Check(ctx, store.DB, "allowed@example.invalid"); !errors.As(err, &lookup) || IsSuppressed(err) {
		t.Fatal("SQL error did not defer lookup", err)
	}
}

func TestU1MutationAuditFailureRollsBackEveryWrite(t *testing.T) {
	store := u1Fixture(t)
	ctx := context.Background()
	first := u1Add(t, store, "email", "existing@example.invalid", "audit-existing")
	u1Exec(t, store.DB, `CREATE FUNCTION reject_u1_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic audit failure'; END $$`)
	u1Exec(t, store.DB, `CREATE TRIGGER reject_u1_audit BEFORE INSERT ON okwhip_suppression_audit FOR EACH ROW EXECUTE FUNCTION reject_u1_audit()`)
	if _, err := store.Add(ctx, Input{Kind: "email", Value: "new@example.invalid", Reason: "manual", Source: "admin"}, Actor{ID: 1, IdempotencyKey: "audit-new-row"}); err == nil {
		t.Fatal("ignored add audit failure")
	}
	if _, err := store.Remove(ctx, first.ID, true, Actor{ID: 1, IdempotencyKey: "audit-remove"}); err == nil {
		t.Fatal("ignored remove audit failure")
	}
	entries := []D1Entry{{Input: Input{Kind: "domain", Value: "import.invalid", Reason: "unsubscribe", Source: "public_page"}, ID: "d1-one", CreatedAt: "2026-11-28T12:00:00.000Z", CreatedBy: "public"}}
	if _, err := store.ImportD1(ctx, entries, Actor{ID: 1, IdempotencyKey: "audit-import"}); err == nil {
		t.Fatal("ignored import audit failure")
	}
	if u1Count(t, store.DB, "okwhip_suppressions") != 1 || u1Count(t, store.DB, "okwhip_suppression_audit") != 1 || !IsSuppressed(Check(ctx, store.DB, "existing@example.invalid")) {
		t.Fatal("failed audit leaked suppression write/removal")
	}
}

func TestU1D1ImportPreservesFirstProvenanceAndRunsOnce(t *testing.T) {
	store := u1Fixture(t)
	entries := []D1Entry{{Input: Input{Kind: "domain", Value: "BÜCHER.Example", Reason: "unsubscribe", Source: "public_page"}, ID: "old-d1-row", CreatedAt: "2026-11-28T12:00:00.000Z", CreatedBy: "public"}}
	ctx := context.Background()
	actor := Actor{ID: 1, IdempotencyKey: "d1-import-once"}
	first, err := store.ImportD1(ctx, entries, actor)
	if err != nil || len(first.Entries) != 1 || first.Entries[0].CreatedAt != 1795867200 || first.Entries[0].CreatedBy != "public" || first.Entries[0].Source != "public_page" {
		t.Fatalf("D1 provenance failed %+v %v", first, err)
	}
	second, err := store.ImportD1(ctx, entries, actor)
	if err != nil || !reflect.DeepEqual(first, second) || u1Count(t, store.DB, "okwhip_suppression_audit") != 1 {
		t.Fatalf("D1 retry not idempotent %+v %v", second, err)
	}
	if _, err = store.ImportD1(ctx, entries, Actor{ID: 1, IdempotencyKey: "d1-import-again"}); err == nil {
		t.Fatal("second D1 import accepted")
	}
}

func TestU1SharedQueueGateSerializesMutationsAndHonorsCancellation(t *testing.T) {
	store := u1Fixture(t)
	ctx := context.Background()
	tx, err := store.DB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = AcquireTx(ctx, tx); err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	_, err = store.Add(short, Input{Kind: "domain", Value: "blocked.invalid", Reason: "manual", Source: "admin"}, Actor{ID: 1, IdempotencyKey: "lock-cancelled"})
	if err == nil || u1Count(t, store.DB, "okwhip_suppressions") != 0 || u1Count(t, store.DB, "okwhip_suppression_audit") != 0 {
		t.Fatal("cancelled lock wait claimed mutation success", err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	u1Add(t, store, "domain", "blocked.invalid", "lock-retry-once")
	if err = Check(ctx, store.DB, "a@sub.blocked.invalid"); !IsSuppressed(err) {
		t.Fatal("mutation did not take effect after shared transaction completed", err)
	}
}
