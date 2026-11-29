package whatsappconsole

import (
	"billionmail-core/internal/service/okwhip/strictjson"
	"encoding/json"
	"reflect"
	"strings"
)

// Every field is explicit, including empty strings and zero/new-object versions.
// DecodeNested rejects aliases, duplicate names, nulls, and open nested objects.
func decode(raw []byte, target any) error {
	if len(raw) == 0 || len(raw) > 32*1024 {
		return strictjson.ErrInvalid
	}
	if err := strictjson.DecodeNested(raw, target); err != nil {
		return err
	}
	return required(raw, reflect.TypeOf(target).Elem())
}
func required(raw []byte, t reflect.Type) error {
	if t.Kind() != reflect.Struct {
		return nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || len(fields) != t.NumField() {
		return strictjson.ErrInvalid
	}
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		name := strings.Split(field.Tag.Get("json"), ",")[0]
		value, ok := fields[name]
		if !ok {
			return strictjson.ErrInvalid
		}
		if err := required(value, field.Type); err != nil {
			return err
		}
	}
	return nil
}
