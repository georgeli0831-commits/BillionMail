package sourcing

import (
	"encoding/json"
	"errors"
)

// Preserve the strict v1 wire contract even for an explicitly empty v2 list.
// omitempty keeps old typed snapshots/idempotency hashes byte-compatible.
func (f *Filters) UnmarshalJSON(raw []byte) error {
	type alias Filters
	var value alias
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	if _, present := fields["company_type_labels"]; present && value.SchemaVersion != 2 {
		return errors.New("custom company types require filter schema v2")
	}
	*f = Filters(value)
	return nil
}
