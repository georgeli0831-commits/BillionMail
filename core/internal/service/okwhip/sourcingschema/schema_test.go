package sourcingschema

import (
	"encoding/json"
	"strings"
	"testing"
)

func emptyFilters(t *testing.T) map[string]any {
	t.Helper()
	var schema map[string]any
	if json.Unmarshal(FilterJSON, &schema) != nil {
		t.Fatal("invalid schema artifact")
	}
	result := map[string]any{}
	for key, raw := range schema["properties"].(map[string]any) {
		property := raw.(map[string]any)
		if property["type"] == "array" {
			result[key] = []any{}
		}
	}
	result["schema_version"] = 1
	result["website"] = "any"
	result["public_email"] = "any"
	result["min_evidence_completeness"] = 0
	result["purchase"] = map[string]any{"from": "", "to": "", "products": []any{}, "hs_codes": []any{}, "min_shipments": 0}
	return result
}

func TestCanonicalFilterLimits(t *testing.T) {
	valid := emptyFilters(t)
	if err := ValidateFilters(valid); err != nil {
		t.Fatal("valid canonical filters refused", err)
	}
	for _, edit := range []func(map[string]any){
		func(v map[string]any) { v["schema_version"] = 999 },
		func(v map[string]any) {
			v["include_all"] = []any{map[string]any{"term": strings.Repeat("字", 101), "match": "exact"}}
		},
		func(v map[string]any) { v["include_any"] = make([]any, 21) },
		func(v map[string]any) { v["exclude"] = []any{map[string]any{"term": "bakery", "match": "magic"}} },
		func(v map[string]any) { v["purchase"].(map[string]any)["from"] = "2026-02-30" },
		func(v map[string]any) { v["surprise"] = true },
		func(v map[string]any) { v["company_types"] = []any{"unknown"} },
		func(v map[string]any) { v["min_evidence_completeness"] = 101 },
	} {
		value := emptyFilters(t)
		edit(value)
		if ValidateFilters(value) == nil {
			t.Fatal("accepted out-of-contract filters")
		}
	}
}

func TestV2CustomLabelsWithoutWeakeningV1(t *testing.T) {
	value := emptyFilters(t)
	value["company_type_labels"] = []any{}
	if ValidateFilters(value) == nil {
		t.Fatal("v2 empty property accepted by v1")
	}
	value["schema_version"] = 2
	value["company_type_labels"] = []any{"Equipment service supplier"}
	if err := ValidateFilters(value); err != nil {
		t.Fatal("valid v2", err)
	}
	value["company_type_labels"] = []any{strings.Repeat("中", 101)}
	if ValidateFilters(value) == nil {
		t.Fatal("unbounded custom labels")
	}
}
