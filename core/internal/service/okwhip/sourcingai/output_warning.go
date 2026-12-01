package sourcingai

import "encoding/json"

const (
	modelOutputPartial    = "MODEL_OUTPUT_PARTIAL"
	modelNoUsableFindings = "MODEL_NO_USABLE_FINDINGS"
	maxOutputWarnings     = 24 // Three supplied pages, at most eight findings each.
)

type OutputWarningField string

func validWarningField(field OutputWarningField) bool {
	switch field {
	case "company_type", "entity_role", "industry", "products", "email", "food_fit_reason", "purchase_signal_reason", "phone", "whatsapp_url":
		return true
	}
	return false
}

func (field OutputWarningField) MarshalJSON() ([]byte, error) {
	if !validWarningField(field) {
		return json.Marshal("")
	}
	return json.Marshal(string(field))
}

func (field *OutputWarningField) UnmarshalJSON(raw []byte) error {
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return ErrInvalid
	}
	*field = ""
	if candidate := OutputWarningField(value); validWarningField(candidate) {
		*field = candidate
	}
	return nil
}

// OutputWarning never contains the discarded value, quotation or source URL.
type OutputWarning struct {
	Field  OutputWarningField `json:"field"`
	Reason OutputErrorReason  `json:"reason"`
}

type validatedOutput struct {
	Findings []Finding
	Warnings []OutputWarning
}

func separableOutputError(reason OutputErrorReason) bool {
	return reason == OutputFactNotVerbatim || reason == OutputQuoteNotVerbatim || reason == OutputSource
}

func mergeOutputWarnings(current, next []OutputWarning) []OutputWarning {
	for _, warning := range next {
		if !validWarningField(warning.Field) || !separableOutputError(warning.Reason) {
			continue
		}
		seen := false
		for _, existing := range current {
			seen = seen || existing == warning
		}
		if !seen && len(current) < maxOutputWarnings {
			current = append(current, warning)
		}
	}
	return current
}
