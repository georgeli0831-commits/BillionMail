package strictjson

import (
	"bytes"
	"encoding/json"
	"io"
	"reflect"
	"strings"
	"unicode/utf8"
)

// DecodeNested extends the exact-key contract to nested strategy, filter and
// import objects. Maps accept dynamic keys; their business allowlist is checked
// by the shared service. Explicit null, aliases and duplicate keys are refused.
func DecodeNested(raw []byte, target interface{}) error {
	t := reflect.TypeOf(target)
	if !utf8.Valid(raw) || t == nil || t.Kind() != reflect.Pointer || reflect.ValueOf(target).IsNil() || t.Elem().Kind() != reflect.Struct {
		return ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if walkValue(d, t.Elem(), 0) != nil || d.Decode(&struct{}{}) != io.EOF {
		return ErrInvalid
	}
	if json.Unmarshal(raw, target) != nil {
		return ErrInvalid
	}
	return nil
}

func fieldsOf(t reflect.Type) map[string]reflect.Type {
	fields := map[string]reflect.Type{}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name := strings.Split(f.Tag.Get("json"), ",")[0]
		if name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		fields[name] = f.Type
	}
	return fields
}

func walkValue(d *json.Decoder, t reflect.Type, depth int) error {
	if depth > 24 {
		return ErrInvalid
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	token, err := d.Token()
	if err != nil || token == nil {
		return ErrInvalid
	}
	switch t.Kind() {
	case reflect.Struct, reflect.Map:
		if token != json.Delim('{') || (t.Kind() == reflect.Map && t.Key().Kind() != reflect.String) {
			return ErrInvalid
		}
		fields := map[string]reflect.Type{}
		if t.Kind() == reflect.Struct {
			fields = fieldsOf(t)
		}
		seen := map[string]bool{}
		for d.More() {
			keyToken, e := d.Token()
			key, ok := keyToken.(string)
			if e != nil || !ok || seen[key] {
				return ErrInvalid
			}
			seen[key] = true
			child, allowed := fields[key]
			if t.Kind() == reflect.Map {
				child, allowed = t.Elem(), true
			}
			if !allowed || walkValue(d, child, depth+1) != nil {
				return ErrInvalid
			}
		}
		end, e := d.Token()
		if e != nil || end != json.Delim('}') {
			return ErrInvalid
		}
	case reflect.Slice, reflect.Array:
		if token != json.Delim('[') {
			return ErrInvalid
		}
		for d.More() {
			if walkValue(d, t.Elem(), depth+1) != nil {
				return ErrInvalid
			}
		}
		end, e := d.Token()
		if e != nil || end != json.Delim(']') {
			return ErrInvalid
		}
	default:
		if _, complex := token.(json.Delim); complex {
			return ErrInvalid
		}
	}
	return nil
}
