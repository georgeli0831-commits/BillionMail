package suppression

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestU1CheckBoundsExclusiveLockWaitAndKeepsShorterDeadline(t *testing.T) {
	store := u1Fixture(t)
	ctx := context.Background()
	tx, err := store.DB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = acquire(ctx, tx, true); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name    string
		timeout time.Duration
		minimum time.Duration
		maximum time.Duration
	}{
		{"default", 0, 2500 * time.Millisecond, 4500 * time.Millisecond},
		{"shorter_parent", 100 * time.Millisecond, 50 * time.Millisecond, time.Second},
	} {
		t.Run(test.name, func(t *testing.T) {
			checkCtx := ctx
			if test.timeout > 0 {
				var cancel context.CancelFunc
				checkCtx, cancel = context.WithTimeout(ctx, test.timeout)
				defer cancel()
			}
			started := time.Now()
			err := Check(checkCtx, store.DB, "synthetic@example.invalid")
			elapsed := time.Since(started)
			var lookup *LookupError
			if !errors.As(err, &lookup) || IsSuppressed(err) || elapsed < test.minimum || elapsed > test.maximum {
				t.Fatalf("unbounded/misclassified check: elapsed=%s error=%v", elapsed, err)
			}
		})
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = Check(ctx, store.DB, "synthetic@example.invalid"); err != nil {
		t.Fatal("lookup did not recover when lock released", err)
	}
	if u1Count(t, store.DB, "okwhip_suppression_audit") != 0 || u1Count(t, store.DB, "okwhip_suppressions") != 0 {
		t.Fatal("timed-out check produced writes")
	}
}
