package whatsappconsole

import "reflect"

// The schema is closed recursively and comes from the same exact Go contracts.
func ArgumentSchema(value any) map[string]any { return schemaType(reflect.TypeOf(value)) }
func schemaType(t reflect.Type) map[string]any {
	if t.Kind() == reflect.Struct {
		props := map[string]any{}
		names := []string{}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			name := f.Tag.Get("json")
			child := schemaType(f.Type)
			bounds(t.Name(), name, child)
			props[name] = child
			names = append(names, name)
		}
		return map[string]any{"type": "object", "additionalProperties": false, "properties": props, "required": names}
	}
	if t.Kind() == reflect.Bool {
		return map[string]any{"type": "boolean"}
	}
	if t.Kind() == reflect.Int || t.Kind() == reflect.Int64 {
		return map[string]any{"type": "integer", "minimum": 0, "maximum": int64(9007199254740991)}
	}
	return map[string]any{"type": "string", "maxLength": 4000}
}
func bounds(owner, name string, s map[string]any) {
	switch name {
	case "id", "company_id", "task_id":
		if owner != "DraftInput" && owner != "TaskInput" && !(owner == "ListInput" && name == "company_id") {
			s["minimum"] = 1
		}
	case "version", "task_version":
		if owner != "DraftInput" && owner != "TaskInput" {
			s["minimum"] = 1
		}
	case "limit":
		s["minimum"], s["maximum"] = 1, 50
	case "offset":
		s["maximum"] = 1000000
	case "idempotency_key":
		s["minLength"], s["maxLength"] = 8, 128
	case "account_ref":
		s["minLength"], s["maxLength"], s["pattern"] = 1, 100, "^[A-Za-z0-9][A-Za-z0-9._:@+-]*$"
	case "user_id":
		s["minLength"], s["maxLength"], s["pattern"] = 1, 200, "^[A-Za-z0-9][A-Za-z0-9._:@+-]*$"
	case "display_name":
		s["minLength"], s["maxLength"] = 1, 200
	case "phone":
		s["maxLength"] = 16
		s["pattern"] = "^$|^\\+[1-9][0-9]{6,14}$"
	case "notes", "source", "caption":
		s["maxLength"] = 1000
		if name == "source" {
			s["minLength"] = 1
		}
	case "query":
		s["maxLength"] = 200
	case "consent_status":
		s["enum"] = []string{"", "unknown", "opted_in", "opted_out"}
	case "status":
		if owner == "ConsentInput" {
			s["const"] = "opted_out"
		} else {
			s["enum"] = []string{"", "open", "done"}
		}
	case "reason":
		s["minLength"], s["maxLength"] = 1, 500
	case "direction":
		s["enum"] = []string{"inbound", "outbound", "note"}
	case "text":
		s["maxLength"] = 4000
		if owner == "NoteInput" {
			s["minLength"] = 1
		}
	case "kind":
		s["enum"] = []string{"text", "image_caption"}
	case "purpose":
		s["const"] = "service"
	case "image_url":
		s["maxLength"] = 2048
	case "language":
		s["maxLength"] = 16
	case "title":
		s["minLength"], s["maxLength"] = 1, 300
	case "at":
		s["minimum"] = 1
	}
}
