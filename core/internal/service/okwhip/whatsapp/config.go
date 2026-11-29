package whatsapp

import (
	"errors"
	"os"
)

var ErrDisabled = errors.New("WhatsApp workspace disabled")
var ErrInvalid = errors.New("invalid WhatsApp workspace request")
var ErrConflict = errors.New("WhatsApp workspace version or idempotency conflict")
var ErrNotFound = errors.New("WhatsApp workspace record unavailable")
var ErrForbidden = errors.New("WhatsApp workspace owner action required")
var ErrBlocked = errors.New("WhatsApp draft blocked by contact policy")
var ErrUnavailable = errors.New("WhatsApp workspace storage unavailable")

func Enabled() bool { return os.Getenv("BILLIONMAIL_OKWHIP_W1_ENABLED") == "true" }

func ValidateConfig() error {
	if Enabled() && (os.Getenv("BILLIONMAIL_OKWHIP_U3_ENABLED") != "true" || os.Getenv("BILLIONMAIL_OKWHIP_U1_ENABLED") != "true" || os.Getenv("BILLIONMAIL_OKWHIP_BM4_ENABLED") != "true") {
		return errors.New("W1 requires U3, U1 and BM4")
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

// Metadata describes implemented capability, not environment variables that
// could falsely imply a usable account or a working provider connection.
func Metadata() Status {
	return Status{Enabled: Enabled(), Provider: "cloud_api", ConnectionStatus: "not_configured", Mode: "manual_workspace", CanSend: false, OfficialWindowStatus: "unknown"}
}
