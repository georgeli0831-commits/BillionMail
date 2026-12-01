package sourcingconsole

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingschema"
	"reflect"
	"strings"
)

// ArgumentSchema derives the closed nested wire contract from the very Go DTOs
// decoded by Execute. The filter property uses the versioned shared artifact.
func ArgumentSchema(value any) map[string]any { return typeSchema(reflect.TypeOf(value)) }

func typeSchema(t reflect.Type) map[string]any {
	if t == reflect.TypeOf(sourcing.Filters{}) {
		return sourcingschema.FilterSchema()
	}
	switch t.Kind() {
	case reflect.Struct:
		properties := map[string]any{}
		required := []string{}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			name := strings.Split(f.Tag.Get("json"), ",")[0]
			if !f.IsExported() || name == "-" {
				continue
			}
			if name == "" {
				name = f.Name
			}
			schema := typeSchema(f.Type)
			boundSchema(t.Name(), name, schema)
			properties[name] = schema
			if !strings.Contains(","+f.Tag.Get("json")+",", ",omitempty,") {
				required = append(required, name)
			}
		}
		return map[string]any{"type": "object", "additionalProperties": false, "properties": properties, "required": required}
	case reflect.Slice:
		return map[string]any{"type": "array", "maxItems": 20, "items": typeSchema(t.Elem())}
	case reflect.Map:
		return map[string]any{"type": "object", "maxProperties": 25, "additionalProperties": typeSchema(t.Elem())}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int64:
		return map[string]any{"type": "integer", "minimum": 0, "maximum": int64(9007199254740991)}
	default:
		return map[string]any{"type": "string", "maxLength": 2000}
	}
}

func boundSchema(owner, name string, s map[string]any) {
	switch name {
	case "target_channel":
		s["enum"] = []string{"", "whatsapp"}
		s["maxLength"] = 32
	case "availability":
		if owner == "ChannelFilters" {
			s["enum"] = []string{"any", "whatsapp_link", "phone_only", "missing"}
		}
	case "provenance":
		if owner == "ChannelFilters" {
			s["enum"] = []string{"any", "sourced", "missing"}
		}
	case "identity":
		if owner == "ChannelFilters" {
			s["enum"] = []string{"any", "linked", "unlinked"}
		}
	case "followup":
		if owner == "ChannelFilters" {
			s["enum"] = []string{"any", "open", "overdue", "none"}
		}
	case "id", "company_id", "contact_id", "strategy_id", "group_id":
		s["minimum"] = 1
		if owner == "CompanyListArgs" && name == "strategy_id" {
			s["minimum"] = 0
		}
	case "limit":
		s["minimum"] = 1
		s["maximum"] = 50
	case "offset":
		s["maximum"] = 1000000
	case "version", "strategy_version":
		if owner != "GetArgs" {
			s["minimum"] = 1
		}
	case "idempotency_key":
		s["minLength"] = 8
		s["maxLength"] = 128
	case "name":
		s["maxLength"] = 200
		if owner == "StrategyCreateArgs" || owner == "StrategyUpdateArgs" {
			s["minLength"] = 1
			s["maxLength"] = 100
		}
	case "query":
		s["maxLength"] = 200
		if owner == "DiscoveryInput" {
			s["minLength"] = 1
			s["maxLength"] = 600
		}
	case "count":
		if owner == "DiscoveryInput" {
			s["minimum"] = 1
			s["maximum"] = 20
		}
	case "search_lang", "ui_lang":
		s["maxLength"] = 16
	case "run_id":
		s["minLength"] = 32
		s["maxLength"] = 32
		s["pattern"] = "^[0-9a-f]{32}$"
	case "cursor":
		s["maxLength"] = 512
	case "max_companies":
		s["minimum"] = 1
		s["maximum"] = 1000
	case "max_queries", "max_pages":
		s["minimum"] = 1
		s["maximum"] = 100
	case "max_model_calls":
		s["maximum"] = 100
	case "max_tokens":
		s["maximum"] = 1000000
	case "review_mode":
		s["const"] = "owner"
	case "terms_confirmed", "confirm":
		s["const"] = true
	case "source_url", "email_source_url", "phone_source_url", "whatsapp_source_url":
		s["maxLength"] = 2048
	case "excerpt":
		s["maxLength"] = 1000
	case "domain", "email":
		s["maxLength"] = 320
	case "reason":
		s["maxLength"] = 500
	case "terms_note":
		s["minLength"] = 1
		s["maxLength"] = 1000
	case "source_name":
		s["minLength"] = 1
		s["maxLength"] = 200
	case "file_name":
		s["maxLength"] = 255
	case "client_declared_sha256":
		s["maxLength"] = 64
	case "country", "state", "company_type_label", "industry", "size_band", "field", "role", "checker":
		s["maxLength"] = 100
	case "columns":
		s["minItems"] = 1
		s["maxItems"] = 60
		s["items"] = map[string]any{"type": "string", "minLength": 1, "maxLength": 100}
	case "rows":
		s["minItems"] = 1
		s["maxItems"] = 1000
		s["items"] = map[string]any{"type": "array", "minItems": 1, "maxItems": 60, "items": map[string]any{"type": "string", "maxLength": 2000}}
	case "mapping":
		s["additionalProperties"] = map[string]any{"type": "integer", "minimum": 0, "maximum": 59}
		s["required"] = []string{"name"}
		s["propertyNames"] = map[string]any{"enum": []string{"name", "domain", "country", "state", "entity_role", "company_type", "company_type_label", "industry", "size_band", "products", "hs_codes", "shipment_date", "shipment_count", "notes", "email", "email_source_url", "contact_name", "phone", "phone_source_url", "whatsapp_url", "whatsapp_source_url"}}
	case "entity_role":
		s["enum"] = []string{"buyer", "forwarder", "broker", "unknown"}
	case "company_type":
		s["enum"] = []string{"importer", "distributor_wholesale", "foodservice_supplier", "bakery", "cafe", "restaurant_group", "dairy_dessert", "other_food", "unknown"}
	case "source_kind":
		s["enum"] = []string{"customs", "open_data", "trade_show", "directory", "vendor", "manual"}
	case "email_source_kind":
		s["enum"] = []string{"company_site", "official_listing", "owner_entered", "vendor"}
	case "verification_status":
		s["enum"] = []string{"none", "valid", "accept_all", "unknown", "invalid"}
	case "kind":
		if owner == "EvidenceInput" {
			s["enum"] = []string{"customs_shipment", "web_page", "listing", "open_data_row", "owner_note"}
		}
	case "label":
		if owner == "EvidenceInput" {
			s["enum"] = []string{"fact", "inference", "unknown"}
		}
	case "status":
		if owner == "StrategyUpdateArgs" {
			s["enum"] = []string{"active", "archived"}
		}
		if owner == "CompanyListArgs" {
			s["enum"] = []string{"", "candidate", "review", "approved", "excluded"}
		}
	case "basis_evidence_ids":
		s["items"] = map[string]any{"type": "integer", "minimum": 1, "maximum": int64(9007199254740991)}
	case "company_ids":
		s["minItems"], s["maxItems"], s["uniqueItems"] = 1, 50, true
		s["items"] = map[string]any{"type": "integer", "minimum": 1, "maximum": int64(9007199254740991)}
	case "urls":
		if owner == "StartInput" {
			s["maxItems"] = 50
		}
		if owner == "CompanyURLs" {
			s["maxItems"] = 3
			s["items"] = map[string]any{"type": "string", "minLength": 1, "maxLength": 2048, "pattern": "^https://"}
		}
	case "mode":
		if owner == "StartInput" {
			s["enum"] = []string{"screen", "research"}
		}
	case "supplier_name":
		s["maxLength"] = 64
	case "model_id":
		s["maxLength"] = 200
	case "shipment_count":
		s["maximum"] = 1000000000
	}
	if owner == "DiscoveryInput" && name == "offset" {
		s["maximum"] = 9
	}
	if s["type"] == "array" && name != "rows" && name != "columns" && name != "urls" {
		if item, ok := s["items"].(map[string]any); ok && item["type"] == "string" {
			item["minLength"] = 1
			item["maxLength"] = 100
		}
	}
}
