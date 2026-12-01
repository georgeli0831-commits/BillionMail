// Package sourcingschema is the single versioned filter contract. The Vue editor
// imports the current version and MCP embeds both closed versions. Historical
// v1 snapshots remain valid without accepting the v2-only custom label field.
package sourcingschema

import (
	_ "embed"
	"encoding/json"
	"errors"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed filters.v1.json
var FilterJSON []byte

//go:embed filters.v2.json
var FilterV2JSON []byte

var once sync.Once
var compiled *jsonschema.Schema
var compileErr error

func FilterSchema() map[string]any {
	versions := []any{}
	for _, raw := range [][]byte{FilterJSON, FilterV2JSON} {
		var value map[string]any
		_ = json.Unmarshal(raw, &value)
		delete(value, "$id")
		delete(value, "$schema")
		versions = append(versions, value)
	}
	var root map[string]any
	_ = json.Unmarshal(FilterV2JSON, &root)
	delete(root, "$id")
	delete(root, "$schema")
	root["properties"].(map[string]any)["schema_version"] = map[string]any{"type": "integer", "enum": []int{1, 2}}
	root["oneOf"] = versions
	return root
}

// Only internal typed Go slices may be nil; the exact wire decoder rejects
// explicit null. Their semantic value is an empty, unrestricted list.
func nonNullLists(value any) any {
	switch typed := value.(type) {
	case nil:
		return []any{}
	case map[string]any:
		for key, entry := range typed {
			typed[key] = nonNullLists(entry)
		}
	case []any:
		for index, entry := range typed {
			typed[index] = nonNullLists(entry)
		}
	}
	return value
}

func ValidateFilters(value any) error {
	once.Do(func() {
		compiler := jsonschema.NewCompiler()
		compiler.AssertFormat()
		var document any
		if compileErr = json.Unmarshal(mustJSON(FilterSchema()), &document); compileErr != nil {
			return
		}
		const resource = "urn:okwhip:sourcing-filters:versions"
		if compileErr = compiler.AddResource(resource, document); compileErr != nil {
			return
		}
		compiled, compileErr = compiler.Compile(resource)
	})
	if compileErr != nil {
		return errors.New("filter schema unavailable")
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return errors.New("invalid filter object")
	}
	var document any
	if json.Unmarshal(raw, &document) != nil || compiled.Validate(nonNullLists(document)) != nil {
		return errors.New("invalid filter object")
	}
	return nil
}

func mustJSON(value any) []byte { raw, _ := json.Marshal(value); return raw }
