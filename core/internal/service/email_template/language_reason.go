package email_template

import (
	"errors"
	"strings"
)

// Reasons are closed diagnostic labels only. No source, output, model errors,
// IDs, offsets or protected values are stored or returned in a reason.
var translationReasons = map[string]bool{
	"OUTPUT_LIMIT": true, "JSON_INVALID": true, "JSON_TRAILING": true,
	"TEXT_COUNT": true, "TEXT_ID_DUPLICATE": true, "TEXT_ID_MISSING": true,
	"TEXT_INVALID": true, "NATIVE_ACTION": true, "PROTECTED_COUNT": true,
	"PROTECTED_VALUE": true, "RESULT_LIMIT": true, "NATIVE_ACTION_CHANGED": true,
	"UNKNOWN": true,
}

type translationValidationError struct{ reason string }

func (e *translationValidationError) Error() string { return ErrTranslation.Error() }
func (e *translationValidationError) Unwrap() error { return ErrTranslation }

func translationInvalid(reason string) error {
	if !translationReasons[reason] {
		reason = "UNKNOWN"
	}
	return &translationValidationError{reason: reason}
}

func translationFailureCode(err error) string {
	reason := "UNKNOWN"
	var validation *translationValidationError
	if errors.As(err, &validation) && translationReasons[validation.reason] {
		reason = validation.reason
	}
	return "invalid_translation:" + reason
}

// Persist the compact closed reason in the existing error_code column. The
// public category stays backward-compatible and needs no schema migration.
func translationFailureFields(code string) (category, reason string) {
	if code == "invalid_translation" {
		return code, ""
	}
	if strings.HasPrefix(code, "invalid_translation:") {
		reason = strings.TrimPrefix(code, "invalid_translation:")
		if !translationReasons[reason] {
			reason = "UNKNOWN"
		}
		return "invalid_translation", reason
	}
	return code, ""
}
