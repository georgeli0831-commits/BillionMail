package sourcingai

import (
	"errors"
	"os"
)

var (
	ErrDisabled      = errors.New("AI sourcing disabled")
	ErrNotConfigured = errors.New("AI research not configured")
	ErrInvalid       = errors.New("invalid AI sourcing request")
	ErrConflict      = errors.New("AI sourcing version or idempotency conflict")
	ErrNotFound      = errors.New("AI sourcing run unavailable")
	ErrBudget        = errors.New("AI sourcing budget reached")
	ErrUsage         = errors.New("model usage is missing or exceeded reservation")
	ErrUnavailable   = errors.New("AI sourcing temporarily unavailable")
)

func Enabled() bool { return os.Getenv("BILLIONMAIL_OKWHIP_U5_ENABLED") == "true" }
func ResearchEnabled() bool {
	return Enabled() && os.Getenv("BILLIONMAIL_OKWHIP_U5_RESEARCH_ENABLED") == "true"
}
func ValidateConfig() error {
	if Enabled() && (os.Getenv("BILLIONMAIL_OKWHIP_U3_ENABLED") != "true" || os.Getenv("BILLIONMAIL_OKWHIP_U1_ENABLED") != "true" || os.Getenv("BILLIONMAIL_OKWHIP_BM4_ENABLED") != "true") {
		return errors.New("U5 requires U3, U1 and BM4")
	}
	return nil
}
func (s *Store) ready() error {
	if !Enabled() {
		return ErrDisabled
	}
	if err := ValidateConfig(); err != nil {
		return err
	}
	if s == nil || s.DB == nil {
		return ErrUnavailable
	}
	return nil
}
