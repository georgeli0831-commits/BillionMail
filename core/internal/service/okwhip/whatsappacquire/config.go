package whatsappacquire

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"errors"
	"os"
)

var ErrDisabled = errors.New("WhatsApp acquisition disabled")
var ErrConflict = errors.New("WhatsApp acquisition idempotency conflict")
var ErrNotFound = errors.New("WhatsApp acquisition run unavailable")

func Enabled() bool { return os.Getenv("BILLIONMAIL_OKWHIP_W2_ENABLED") == "true" }
func ValidateConfig() error {
	if !Enabled() {
		return nil
	}
	if !whatsapp.Enabled() || !sourcing.Enabled() {
		return errors.New("W2 requires W1, U3, U1 and BM4")
	}
	return whatsapp.ValidateConfig()
}
func (s *Store) ready() error {
	if !Enabled() {
		return ErrDisabled
	}
	if err := ValidateConfig(); err != nil {
		return err
	}
	if s == nil || s.DB == nil {
		return errors.New("missing WhatsApp acquisition database")
	}
	return nil
}
