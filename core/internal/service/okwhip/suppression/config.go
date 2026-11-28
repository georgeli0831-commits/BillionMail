// Okwhip modification, 2026-11-29: opt-in global suppression policy.
package suppression

import (
	"errors"
	"os"
)

func Enabled() bool { return os.Getenv("BILLIONMAIL_OKWHIP_U1_ENABLED") == "true" }

func ValidateConfig() error {
	if Enabled() && os.Getenv("BILLIONMAIL_OKWHIP_BM4_ENABLED") != "true" {
		return errors.New("U1 requires BILLIONMAIL_OKWHIP_BM4_ENABLED=true")
	}
	return nil
}

var ErrDisabled = errors.New("U1 is disabled")

type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

// ErrSuppressed is a permanent policy refusal, distinct from a retryable lookup.
type ErrSuppressed struct {
	Recipient string
	Entry     Entry
}

func (e *ErrSuppressed) Error() string { return "recipient is suppressed" }

type LookupError struct{ Err error }

func (e *LookupError) Error() string { return "suppression lookup unavailable" }
func (e *LookupError) Unwrap() error { return e.Err }

func IsSuppressed(err error) bool {
	var suppressed *ErrSuppressed
	return errors.As(err, &suppressed)
}

// RecipientError is a permanent send-address failure, never a storage outage or
// an administrative suppression-entry validation error. Keep the original bytes.
type RecipientError struct {
	Recipient string
	Reason    string
}

func (e *RecipientError) Error() string { return "invalid recipient: " + e.Reason }

func IsRecipientError(err error) bool {
	var recipient *RecipientError
	return errors.As(err, &recipient)
}
