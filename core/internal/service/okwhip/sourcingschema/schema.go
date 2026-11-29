// Package sourcingschema is the single versioned filter contract. The Vue editor
// imports filters.v1.json and MCP embeds the same document in its input schema.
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

var once sync.Once
var compiled *jsonschema.Schema
var compileErr error

func FilterSchema() map[string]any {
	var value map[string]any
	_ = json.Unmarshal(FilterJSON, &value)
	delete(value, "$id")
	delete(value, "$schema")
	return value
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
		if compileErr = json.Unmarshal(FilterJSON, &document); compileErr != nil {
			return
		}
		const resource = "urn:okwhip:sourcing-filters:v1"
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
