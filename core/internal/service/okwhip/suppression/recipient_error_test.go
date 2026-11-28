package suppression

import (
	"context"
	"errors"
	"testing"
)

func TestU1RecipientErrorsRemainPermanent(t *testing.T) {
	store := u1Fixture(t)
	for _, original := range []string{"bad@@example.invalid", "用户@example.invalid", "Display <recipient@example.invalid>"} {
		for _, check := range []struct {
			name string
			run  func() error
		}{
			{"check", func() error { return Check(context.Background(), store.DB, original) }},
			{"dispatch", func() error { return CheckDispatch(context.Background(), store.DB, "api", 1, original) }},
		} {
			t.Run(check.name+"/"+original, func(t *testing.T) {
				err := check.run()
				var invalid *RecipientError
				var lookup *LookupError
				var admin *ValidationError
				if !errors.As(err, &invalid) || errors.As(err, &lookup) || errors.As(err, &admin) || IsSuppressed(err) || invalid.Recipient != original || invalid.Reason == "" {
					t.Fatalf("recipient error lost classification/original bytes: %#v", err)
				}
			})
		}
		_, err := Normalize("email", original)
		var admin *ValidationError
		if !errors.As(err, &admin) || IsRecipientError(err) {
			t.Fatalf("administrative validation type changed: %#v", err)
		}
	}
	if u1Count(t, store.DB, "okwhip_suppressed_dispatch") != 0 {
		t.Fatal("invalid recipients created suppression decisions")
	}
}
