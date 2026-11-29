package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"errors"
	"os"
)

var ErrDisabled = errors.New("U3 local search is disabled")
var ErrConflict = errors.New("search idempotency conflict")
var ErrNotFound = errors.New("search run not found")
var ErrNotConfigured = errors.New("search provider is not configured")
var ErrStorageRightsRequired = errors.New("search provider storage rights confirmation required")

func Enabled() bool { return os.Getenv("BILLIONMAIL_OKWHIP_U3_SEARCH_ENABLED") == "true" }

func ValidateConfig() error {
	if Enabled() && !sourcing.Enabled() {
		return errors.New("U3 search requires U3")
	}
	if Enabled() {
		return sourcing.ValidateConfig()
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
		return errors.New("missing search database")
	}
	return nil
}
