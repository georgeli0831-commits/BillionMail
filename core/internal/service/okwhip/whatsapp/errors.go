package whatsapp

import (
	"context"
	"errors"
)

func safeError(err error) error {
	if err == nil {
		return nil
	}
	for _, known := range []error{ErrDisabled, ErrInvalid, ErrConflict, ErrNotFound, ErrForbidden, ErrBlocked, ErrUnavailable, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, known) {
			return known
		}
	}
	return ErrUnavailable
}
