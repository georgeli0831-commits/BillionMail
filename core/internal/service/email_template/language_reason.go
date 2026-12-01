package email_template

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// Reasons are closed diagnostic labels only. No source, output, model errors,
// IDs, offsets or protected values are stored or returned in a reason.
var translationReasons = map[string]bool{
	"OUTPUT_LIMIT": true, "JSON_INVALID": true, "JSON_TRAILING": true,
	"JSON_EMPTY": true, "JSON_SYNTAX": true, "JSON_TYPE": true, "JSON_UNKNOWN_FIELD": true,
	"TEXT_COUNT": true, "TEXT_ID_DUPLICATE": true, "TEXT_ID_MISSING": true,
	"TEXT_INVALID": true, "NATIVE_ACTION": true, "PROTECTED_COUNT": true,
	"PROTECTED_VALUE": true, "RESULT_LIMIT": true, "NATIVE_ACTION_CHANGED": true,
	"UNKNOWN": true,
}

// Classify only an already-rejected first Decode. Never change its acceptance
// predicate, strip fences, repair output, or expose decoder keys/offsets/values.
func translationJSONInvalid(raw string, err error) error {
	if strings.TrimSpace(raw) == "" {
		return translationInvalid("JSON_EMPTY")
	}
	var syntax *json.SyntaxError
	if errors.As(err, &syntax) || errors.Is(err, io.ErrUnexpectedEOF) {
		return translationInvalid("JSON_SYNTAX")
	}
	var shape *json.UnmarshalTypeError
	if errors.As(err, &shape) {
		return translationInvalid("JSON_TYPE")
	}
	// encoding/json exposes no typed unknown-field error. Inspect only its
	// fixed prefix internally; the model-controlled field name is discarded.
	if strings.HasPrefix(err.Error(), "json: unknown field ") {
		return translationInvalid("JSON_UNKNOWN_FIELD")
	}
	return translationInvalid("JSON_INVALID")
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
