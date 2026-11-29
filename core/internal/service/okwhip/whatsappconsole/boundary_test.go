package whatsappconsole

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/strictjson"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestExactNestedAndExplicitFields(t *testing.T) {
	good := `{"id":1,"version":2,"draft":{"id":0,"version":0,"purpose":"service","kind":"text","text":"Synthetic service reply","caption":"","image_url":"","language":"en"},"idempotency_key":"synthetic-operation"}`
	var args DraftArgs
	if err := decode([]byte(good), &args); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		strings.Replace(good, `"version":2`, `"Version":2`, 1),
		strings.Replace(good, `"version":2`, `"version":2,"version":2`, 1),
		strings.Replace(good, `"draft":{`, `"draft":{"owner":true,`, 1),
		strings.Replace(good, `"purpose":"service",`, "", 1),
		strings.Replace(good, `"caption":""`, `"caption":null`, 1),
		strings.Replace(good, `"idempotency_key"`, `"key"`, 1),
		good + `{}`, strings.Repeat(" ", 32*1024) + good,
	} {
		if err := decode([]byte(raw), &args); !errors.Is(err, strictjson.ErrInvalid) {
			t.Fatal("unsafe or incomplete contract accepted")
		}
	}
}
func TestDisabledBeforeAnyDatabaseAccess(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_W1_ENABLED", "false")
	_, _, err := Execute(context.Background(), nil, authz.Principal{}, authz.WhatsAppMetadata, []byte(`{}`), nil)
	if !errors.Is(err, whatsapp.ErrDisabled) {
		t.Fatal(err)
	}
}
func TestAllDependenciesRequired(t *testing.T) {
	flags := []string{"BILLIONMAIL_OKWHIP_W1_ENABLED", "BILLIONMAIL_OKWHIP_U3_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"}
	for _, missing := range flags {
		t.Run(missing, func(t *testing.T) {
			for _, flag := range flags {
				t.Setenv(flag, "true")
			}
			t.Setenv(missing, "false")
			if authz.WhatsAppAvailable() {
				t.Fatal("dependency bypass")
			}
		})
	}
}
func TestSchemasAreClosedAndConsentIsOptOutOnly(t *testing.T) {
	s := ArgumentSchema(ConsentArgs{})
	if s["additionalProperties"] != false {
		t.Fatal("open schema")
	}
	nested := s["properties"].(map[string]any)["consent"].(map[string]any)
	if nested["additionalProperties"] != false || nested["properties"].(map[string]any)["status"].(map[string]any)["const"] != "opted_out" {
		t.Fatal("MCP can declare consent")
	}
	draft := ArgumentSchema(DraftArgs{})["properties"].(map[string]any)["draft"].(map[string]any)
	if draft["properties"].(map[string]any)["purpose"].(map[string]any)["const"] != "service" {
		t.Fatal("marketing draft advertised")
	}
}
