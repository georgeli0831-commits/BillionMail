package sourcing

import (
	"errors"
	"os"
)

func Enabled() bool { return os.Getenv("BILLIONMAIL_OKWHIP_U3_ENABLED") == "true" }

func ValidateConfig() error {
	if Enabled() && (os.Getenv("BILLIONMAIL_OKWHIP_U1_ENABLED") != "true" || os.Getenv("BILLIONMAIL_OKWHIP_BM4_ENABLED") != "true") {
		return errors.New("U3 requires U1 and BM4")
	}
	return nil
}

var ErrDisabled = errors.New("U3 is disabled")
var ErrConflict = errors.New("sourcing version or idempotency conflict")
var ErrNotFound = errors.New("sourcing record not found")
var ErrApproval = errors.New("candidate is not eligible for owner approval")

type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

func invalid(message string) error { return &ValidationError{Message: message} }
