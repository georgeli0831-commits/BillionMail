package suppression

import (
	"context"
	"errors"
	"testing"

	"github.com/gogf/gf/v2/database/gdb"
)

func TestUMSuppressionActorAndCompletionAreAtomic(t *testing.T) {
	store := u1Fixture(t)
	ctx := context.Background()
	u1Exec(t, store.DB, `CREATE TABLE um_completion(id TEXT PRIMARY KEY,policy_id BIGINT)`)
	input := Input{Kind: "email", Value: "Synthetic@Example.invalid", Reason: "synthetic request", Source: "agent:codex-desktop"}
	actor := Actor{ID: 7, Label: "agent:codex-desktop", IdempotencyKey: "um-atomic-add"}
	actor.AfterTx = func(ctx context.Context, tx gdb.TX, result Result) error {
		_, err := tx.Exec(`INSERT INTO um_completion VALUES ('failed',?)`, result.Entries[0].ID)
		if err != nil {
			return err
		}
		return errors.New("synthetic completion refusal")
	}
	if entry, err := store.Add(ctx, input, actor); err == nil || entry.ID != 0 {
		t.Fatalf("completion failure claimed success: %+v %v", entry, err)
	}
	for _, table := range []string{"okwhip_suppressions", "okwhip_suppression_audit", "um_completion"} {
		if got := u1Count(t, store.DB, table); got != 0 {
			t.Fatalf("partial %s=%d", table, got)
		}
	}
	actor.AfterTx = func(ctx context.Context, tx gdb.TX, result Result) error {
		_, err := tx.Exec(`INSERT INTO um_completion VALUES ('first',?)`, result.Entries[0].ID)
		return err
	}
	first, err := store.Add(ctx, input, actor)
	if err != nil || first.CreatedBy != actor.Label || first.Value != "synthetic@example.invalid" {
		t.Fatalf("trusted actor not preserved: %+v %v", first, err)
	}
	actor.AfterTx = func(ctx context.Context, tx gdb.TX, result Result) error {
		_, err := tx.Exec(`INSERT INTO um_completion VALUES ('replay',?)`, result.Entries[0].ID)
		return err
	}
	replay, err := store.Add(ctx, input, actor)
	if err != nil || replay != first {
		t.Fatalf("replay changed: %+v %v", replay, err)
	}
	if u1Count(t, store.DB, "okwhip_suppressions") != 1 || u1Count(t, store.DB, "okwhip_suppression_audit") != 1 || u1Count(t, store.DB, "um_completion") != 2 {
		t.Fatal("fresh and replay completion must commit without duplicating policy/audit")
	}
	actor.AfterTx = func(context.Context, gdb.TX, Result) error { return errors.New("synthetic replay audit failure") }
	if entry, err := store.Add(ctx, input, actor); err == nil || entry.ID != 0 {
		t.Fatalf("failed replay claimed success: %+v %v", entry, err)
	}
	if u1Count(t, store.DB, "okwhip_suppressions") != 1 || u1Count(t, store.DB, "um_completion") != 2 {
		t.Fatal("failed replay changed prior committed results")
	}
}

func TestUMSuppressionCompletionCommitFailureRollsBack(t *testing.T) {
	store := u1Fixture(t)
	ctx := context.Background()
	for _, query := range []string{
		`CREATE TABLE um_completion(id INT PRIMARY KEY,policy_id BIGINT)`,
		`CREATE FUNCTION um_reject_completion() RETURNS TRIGGER LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic commit refusal'; END $$`,
		`CREATE CONSTRAINT TRIGGER um_completion_commit AFTER INSERT ON um_completion DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION um_reject_completion()`,
	} {
		u1Exec(t, store.DB, query)
	}
	actor := Actor{ID: 9, Label: "agent:claude-desktop", IdempotencyKey: "um-commit-add", AfterTx: func(ctx context.Context, tx gdb.TX, result Result) error {
		_, err := tx.Exec(`INSERT INTO um_completion VALUES (1,?)`, result.Entries[0].ID)
		return err
	}}
	input := Input{Kind: "email", Value: "commit@example.invalid", Reason: "synthetic request", Source: "agent:claude-desktop"}
	if entry, err := store.Add(ctx, input, actor); err == nil || entry.ID != 0 {
		t.Fatalf("failed COMMIT returned success: %+v %v", entry, err)
	}
	for _, table := range []string{"okwhip_suppressions", "okwhip_suppression_audit", "um_completion"} {
		if got := u1Count(t, store.DB, table); got != 0 {
			t.Fatalf("failed COMMIT left %s=%d", table, got)
		}
	}
	u1Exec(t, store.DB, `DROP TRIGGER um_completion_commit ON um_completion`)
	if entry, err := store.Add(ctx, input, actor); err != nil || entry.ID == 0 {
		t.Fatalf("repaired retry failed: %+v %v", entry, err)
	}
	for _, table := range []string{"okwhip_suppressions", "okwhip_suppression_audit", "um_completion"} {
		if got := u1Count(t, store.DB, table); got != 1 {
			t.Fatalf("retry %s=%d", table, got)
		}
	}
}

func TestUMSuppressionTrustedLabelValidation(t *testing.T) {
	store := u1Fixture(t)
	for _, label := range []string{"public", "system", "agent:", "agent:Wrong", "agent:bad client"} {
		_, err := store.Add(context.Background(), Input{Kind: "email", Value: "invalid-label@example.invalid", Reason: "synthetic", Source: "synthetic"}, Actor{ID: 1, Label: label, IdempotencyKey: "um-bad-label"})
		var invalid *ValidationError
		if !errors.As(err, &invalid) {
			t.Fatalf("accepted untrusted label %q: %v", label, err)
		}
	}
	if u1Count(t, store.DB, "okwhip_suppressions") != 0 {
		t.Fatal("invalid labels wrote policy")
	}
}
