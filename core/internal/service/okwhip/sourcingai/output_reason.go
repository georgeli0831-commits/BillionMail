package sourcingai

import (
	"bytes"
	"encoding/json"
	"errors"
	"unicode/utf8"
)

// OutputErrorReason is a closed diagnostic code, never model text or a source
// value. It adds detail without changing the MODEL_OUTPUT_INVALID contract.
type OutputErrorReason string

func (reason OutputErrorReason) MarshalJSON() ([]byte, error) {
	if !validOutputReason(reason) {
		return json.Marshal("")
	}
	return json.Marshal(string(reason))
}

func (reason *OutputErrorReason) UnmarshalJSON(raw []byte) error {
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return errors.New("invalid output diagnostic code")
	}
	*reason = ""
	if candidate := OutputErrorReason(value); validOutputReason(candidate) {
		*reason = candidate
	}
	return nil
}

const (
	OutputJSONSyntax       OutputErrorReason = "JSON_SYNTAX"
	OutputJSONEncoding     OutputErrorReason = "JSON_ENCODING"
	OutputJSONType         OutputErrorReason = "JSON_TYPE"
	OutputJSONField        OutputErrorReason = "JSON_FIELD_NAME"
	OutputJSONDuplicate    OutputErrorReason = "JSON_DUPLICATE_FIELD"
	OutputJSONNull         OutputErrorReason = "JSON_NULL"
	OutputJSONContract     OutputErrorReason = "JSON_CONTRACT"
	OutputSize             OutputErrorReason = "OUTPUT_SIZE_LIMIT"
	OutputFindingLimit     OutputErrorReason = "FINDING_LIMIT"
	OutputField            OutputErrorReason = "FIELD_NAME"
	OutputDuplicateField   OutputErrorReason = "FIELD_DUPLICATE"
	OutputValueBounds      OutputErrorReason = "VALUE_BOUNDS"
	OutputQuoteBounds      OutputErrorReason = "QUOTE_BOUNDS"
	OutputLabel            OutputErrorReason = "LABEL_UNKNOWN"
	OutputUnknownValue     OutputErrorReason = "UNKNOWN_NOT_EMPTY"
	OutputSource           OutputErrorReason = "SOURCE_URL_NOT_SEEN"
	OutputQuoteEmpty       OutputErrorReason = "QUOTE_EMPTY"
	OutputValueEmpty       OutputErrorReason = "VALUE_EMPTY"
	OutputQuoteNotVerbatim OutputErrorReason = "QUOTE_NOT_VERBATIM"
	OutputFactNotVerbatim  OutputErrorReason = "FACT_VALUE_NOT_VERBATIM"
	OutputInferenceLabel   OutputErrorReason = "INFERENCE_LABEL_REQUIRED"
	OutputCompanyType      OutputErrorReason = "COMPANY_TYPE_UNKNOWN"
	OutputEntityRole       OutputErrorReason = "ENTITY_ROLE_UNKNOWN"
	OutputEmailLabel       OutputErrorReason = "EMAIL_FACT_REQUIRED"
	OutputContactLabel     OutputErrorReason = "CONTACT_FACT_REQUIRED"
	OutputContactQuote     OutputErrorReason = "CONTACT_VALUE_NOT_VERBATIM"
	OutputContactSource    OutputErrorReason = "CONTACT_SOURCE_NOT_COMPANY"
	OutputContactTime      OutputErrorReason = "CONTACT_TIME_INVALID"
	OutputContactValue     OutputErrorReason = "CONTACT_VALUE_INVALID"
	OutputResponseChoices  OutputErrorReason = "MODEL_RESPONSE_CHOICES"
	OutputResponseFinish   OutputErrorReason = "MODEL_RESPONSE_FINISH_REASON"
	OutputResponseTools    OutputErrorReason = "MODEL_RESPONSE_TOOL_CALLS"
)

func validOutputReason(reason OutputErrorReason) bool {
	switch reason {
	case OutputJSONSyntax, OutputJSONEncoding, OutputJSONType, OutputJSONField,
		OutputJSONDuplicate, OutputJSONNull, OutputJSONContract, OutputSize,
		OutputFindingLimit, OutputField, OutputDuplicateField, OutputValueBounds,
		OutputQuoteBounds, OutputLabel, OutputUnknownValue, OutputSource,
		OutputQuoteEmpty, OutputValueEmpty, OutputQuoteNotVerbatim,
		OutputFactNotVerbatim, OutputInferenceLabel, OutputCompanyType,
		OutputEntityRole, OutputEmailLabel, OutputContactLabel, OutputContactQuote,
		OutputContactSource, OutputContactTime, OutputContactValue,
		OutputResponseChoices, OutputResponseFinish, OutputResponseTools:
		return true
	}
	return false
}

type modelOutputError struct{ reason OutputErrorReason }

func (e *modelOutputError) Error() string { return ErrInvalid.Error() }
func (e *modelOutputError) Unwrap() error { return ErrInvalid }

func invalidOutput(reason OutputErrorReason) error {
	if !validOutputReason(reason) {
		reason = OutputJSONContract
	}
	return &modelOutputError{reason: reason}
}

func outputErrorReason(err error) OutputErrorReason {
	var output *modelOutputError
	if errors.As(err, &output) && validOutputReason(output.reason) {
		return output.reason
	}
	return ""
}

// This runs only after the shared strict decoder has rejected the response.
// It explains that rejection; it never accepts output or returns input values.
func diagnoseOutputJSON(raw []byte) OutputErrorReason {
	if !utf8.Valid(raw) {
		return OutputJSONEncoding
	}
	if !json.Valid(raw) {
		return OutputJSONSyntax
	}
	root, reason := diagnosticObject(raw, map[string]bool{"findings": true})
	if reason != "" {
		return reason
	}
	var findings []json.RawMessage
	if json.Unmarshal(root["findings"], &findings) != nil {
		return OutputJSONType
	}
	fields := map[string]bool{"field": true, "value": true, "label": true, "quote": true, "source_url": true}
	for _, finding := range findings {
		values, reason := diagnosticObject(finding, fields)
		if reason != "" {
			return reason
		}
		for _, value := range values {
			var text string
			if json.Unmarshal(value, &text) != nil {
				return OutputJSONType
			}
		}
	}
	return OutputJSONContract
}

func diagnosticObject(raw []byte, allowed map[string]bool) (map[string]json.RawMessage, OutputErrorReason) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, OutputJSONNull
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('{') {
		return nil, OutputJSONType
	}
	values := map[string]json.RawMessage{}
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok || !allowed[key] {
			return nil, OutputJSONField
		}
		if _, duplicate := values[key]; duplicate {
			return nil, OutputJSONDuplicate
		}
		var value json.RawMessage
		if decoder.Decode(&value) != nil {
			return nil, OutputJSONSyntax
		}
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return nil, OutputJSONNull
		}
		values[key] = value
	}
	return values, ""
}
